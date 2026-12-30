package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	sdk "github.com/eclipse-iofog/iofog-go-sdk/v3/pkg/microservices"
	"github.com/eclipse-iofog/router/internal/config"
	qdr "github.com/eclipse-iofog/router/internal/qdr"
	rt "github.com/eclipse-iofog/router/internal/router"
	"github.com/eclipse-iofog/router/internal/watch"
)

var (
	router *rt.Router
)

func init() {
	router = new(rt.Router)
	router.Config = &rt.Config{
		SslProfiles: make(map[string]qdr.SslProfile),
		Listeners:   make(map[string]qdr.Listener),
		Connectors:  make(map[string]qdr.Connector),
		Addresses:   make(map[string]qdr.Address),
		LogConfig:   make(map[string]qdr.LogConfig),
		Bridges: qdr.BridgeConfig{
			TCPListeners:  make(map[string]qdr.TCPEndpoint),
			TCPConnectors: make(map[string]qdr.TCPEndpoint),
		},
	}
}

func main() {
	var err error
	if config.IsKubernetesRouterMode() {
		err = runKubernetesMode()
	} else {
		err = runPotMode()
	}
	if err != nil {
		log.Fatal(err)
	}
}

func runKubernetesMode() error {
	configPath := config.GetConfigPath()
	// Config file is volume-mounted by the operator at QDROUTERD_CONF; retry briefly if not yet present.
	var data []byte
	var err error
	for i := 0; i < 30; i++ {
		data, err = os.ReadFile(configPath)
		if err == nil {
			break
		}
		if os.IsNotExist(err) && i < 29 {
			time.Sleep(time.Second)
			continue
		}
		log.Printf("Failed to read router config from %s: %v", configPath, err)
		return fmt.Errorf("failed to read router config from %s: %w", configPath, err)
	}
	qdrConfig, err := qdr.UnmarshalRouterConfig(string(data))
	if err != nil {
		log.Printf("Failed to unmarshal router config: %v", err)
		return fmt.Errorf("failed to unmarshal router config: %w", err)
	}
	router.Config = &rt.Config{
		Metadata:    qdrConfig.Metadata,
		SslProfiles: qdrConfig.SslProfiles,
		Listeners:   qdrConfig.Listeners,
		Connectors:  qdrConfig.Connectors,
		Addresses:   qdrConfig.Addresses,
		LogConfig:   qdrConfig.LogConfig,
		SiteConfig:  qdrConfig.SiteConfig,
		Bridges:     qdrConfig.Bridges,
	}
	exitChannel := make(chan error)
	go router.StartRouter(exitChannel)
	ctx := context.Background()
	var lastAppliedMu sync.Mutex
	lastApplied := string(data)
	go watch.ConfigFile(ctx, configPath, func(configJSON string) error {
		lastAppliedMu.Lock()
		same := lastApplied == configJSON
		lastAppliedMu.Unlock()
		if same {
			return nil
		}
		qdrConfig, err := qdr.UnmarshalRouterConfig(configJSON)
		if err != nil {
			log.Printf("ERROR: Failed to unmarshal router config from file: %v", err)
			return err
		}
		newConfig := &rt.Config{
			Metadata:    qdrConfig.Metadata,
			SslProfiles: qdrConfig.SslProfiles,
			Listeners:   qdrConfig.Listeners,
			Connectors:  qdrConfig.Connectors,
			Addresses:   qdrConfig.Addresses,
			LogConfig:   qdrConfig.LogConfig,
			SiteConfig:  qdrConfig.SiteConfig,
			Bridges:     qdrConfig.Bridges,
		}
		if err := router.UpdateRouter(newConfig); err != nil {
			log.Printf("ERROR: Failed to update router from config file: %v", err)
			return err
		}
		lastAppliedMu.Lock()
		lastApplied = configJSON
		lastAppliedMu.Unlock()
		return nil
	})
	go watch.SSLProfileDir(ctx, config.GetSSLProfilePath(), router.OnSSLProfilesFromDisk)
	<-exitChannel //nolint:errcheck // the wrapper exits 0 after the router process exits, by design
	return nil
}

func runPotMode() error {
	edgeletClient, clientError := sdk.NewDefaultEdgeletAPIClient()
	if clientError != nil {
		return clientError
	}
	if err := updateConfig(edgeletClient, router.Config, startAttemptLimit); err != nil {
		return err
	}
	confChannel := edgeletClient.EstablishControlWsConnection(0)
	exitChannel := make(chan error)
	go router.StartRouter(exitChannel)
	ctx := context.Background()
	go watch.SSLProfileDir(ctx, config.GetSSLProfilePath(), router.OnSSLProfilesFromDisk)
	for {
		select {
		case <-exitChannel: //nolint:errcheck // the wrapper exits 0 after the router process exits, by design
			return nil
		case <-confChannel:
			newConfig := &rt.Config{
				SslProfiles: make(map[string]qdr.SslProfile),
				Listeners:   make(map[string]qdr.Listener),
				Connectors:  make(map[string]qdr.Connector),
				Addresses:   make(map[string]qdr.Address),
				LogConfig:   make(map[string]qdr.LogConfig),
				Bridges: qdr.BridgeConfig{
					TCPListeners:  make(map[string]qdr.TCPEndpoint),
					TCPConnectors: make(map[string]qdr.TCPEndpoint),
				},
			}
			if err := updateConfig(edgeletClient, newConfig, updateAttemptLimit); err != nil {
				log.Printf("Error updating config from EdgeletAPI: %v", err)
			} else {
				if err := updateRouter(newConfig); err != nil {
					log.Printf("Error updating router: %v", err)
				}
			}
		}
	}
}

// updateRouter applies newConfig to the running router. It tries again after a failure, because no
// later event follows when, for example, the router still starts and doesn't accept connections yet.
func updateRouter(newConfig *rt.Config) error {
	const attemptLimit = 5
	for attempt := 1; ; attempt++ {
		err := router.UpdateRouter(newConfig)
		if err == nil || attempt == attemptLimit {
			return err
		}
		log.Printf("WARN: Failed to update the router (attempt %d/%d): %v", attempt, attemptLimit, err)
		time.Sleep(time.Duration(attempt) * time.Second)
	}
}

// configClient is the part of the EdgeletAPI client that updateConfig needs.
type configClient interface {
	GetConfigIntoStruct(config any) error
}

const (
	// startAttemptLimit gives Edgelet about 50 seconds. It can refuse the token of the router for
	// some time, for example while the node is provisioned again.
	startAttemptLimit  = 15
	updateAttemptLimit = 5
	maxConfigPause     = 4 * time.Second
)

// sleep is replaced in tests.
var sleep = time.Sleep

func updateConfig(edgeletClient configClient, config any, attemptLimit int) error {
	var lastErr error

	for attempt := 1; attempt <= attemptLimit; attempt++ {
		lastErr = edgeletClient.GetConfigIntoStruct(config)
		if lastErr == nil {
			return nil
		}
		if attempt == attemptLimit {
			break
		}
		log.Printf("WARN: Failed to get config from ioFog local API (attempt %d/%d): %v", attempt, attemptLimit, lastErr)
		sleep(min(time.Duration(attempt)*time.Second, maxConfigPause))
	}

	var authErr *sdk.AuthMaterialError
	if errors.As(lastErr, &authErr) {
		return fmt.Errorf("failed to load ioFog service-account auth material: %w", lastErr)
	}
	var apiErr *sdk.EdgeletAPIError
	if errors.As(lastErr, &apiErr) {
		return fmt.Errorf("EdgeletAPI returned an error while getting config: %w", lastErr)
	}
	return fmt.Errorf("update config failed after %d attempts: %w", attemptLimit, lastErr)
}
