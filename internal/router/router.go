package router

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/eclipse-iofog/router/internal/config"
	"github.com/eclipse-iofog/router/internal/exec"
	"github.com/eclipse-iofog/router/internal/qdr"
)

type Config struct {
	Metadata    qdr.RouterMetadata
	SslProfiles map[string]qdr.SslProfile
	Listeners   map[string]qdr.Listener
	Connectors  map[string]qdr.Connector
	Addresses   map[string]qdr.Address
	LogConfig   map[string]qdr.LogConfig
	SiteConfig  *qdr.SiteConfig
	Bridges     qdr.BridgeConfig
}

type Router struct {
	Config *Config
	// mu keeps configuration updates and certificate updates apart. They arrive on different goroutines.
	mu sync.Mutex
}

// managementClient is the part of the router's management API that a configuration update needs.
type managementClient interface {
	CreateSslProfile(profile qdr.SslProfile) error
	GetLocalConnectors() (map[string]qdr.Connector, error)
	UpdateConnectorConfig(changes *qdr.ConnectorDifference) error
	GetLocalBridgeConfig() (*qdr.BridgeConfig, error)
	UpdateLocalBridgeConfig(changes *qdr.BridgeConfigDifference) error
}

// applyConfig brings the connectors and the TCP bridges of the running router in line with newConfig.
// A connector that fails doesn't keep the bridges from being updated.
func applyConfig(client managementClient, newConfig *Config) error {
	return errors.Join(applyConnectors(client, newConfig), applyBridges(client, newConfig))
}

func applyConnectors(client managementClient, newConfig *Config) error {
	current, err := client.GetLocalConnectors()
	if err != nil {
		return fmt.Errorf("failed to get current connectors: %w", err)
	}
	changes := qdr.ConnectorsDifference(current, &qdr.RouterConfig{
		SslProfiles: newConfig.SslProfiles,
		Connectors:  newConfig.Connectors,
	}, nil)
	if changes.Empty() {
		return nil
	}
	for name, profile := range changes.AddedSslProfiles {
		if name == "" || profile.Name == "" {
			continue
		}
		if err := client.CreateSslProfile(profile); err != nil {
			return fmt.Errorf("failed to create SSL profile %s: %w", name, err)
		}
	}
	if err := client.UpdateConnectorConfig(changes); err != nil {
		return fmt.Errorf("failed to update connectors: %w", err)
	}
	return nil
}

func applyBridges(client managementClient, newConfig *Config) error {
	current, err := client.GetLocalBridgeConfig()
	if err != nil {
		return fmt.Errorf("failed to get current bridge config: %w", err)
	}
	changes := current.Difference(&newConfig.Bridges)
	log.Printf("DEBUG: Bridge config changes: %+v", changes)
	if err := client.UpdateLocalBridgeConfig(changes); err != nil {
		return fmt.Errorf("failed to update bridge config: %w", err)
	}
	return nil
}

func (r *Router) UpdateRouter(newConfig *Config) error {
	log.Print("DEBUG: Starting router configuration update")
	r.mu.Lock()
	defer r.mu.Unlock()

	// Create agent pool and get client
	log.Print("DEBUG: Creating agent pool")
	agentPool := qdr.NewAgentPool("amqp://localhost:5672", nil)
	client, err := agentPool.Get()
	if err != nil {
		log.Printf("ERROR: Failed to get client from pool: %v", err)
		return fmt.Errorf("failed to get client from pool: %w", err)
	}
	defer func() { _ = client.Close() }()

	if err := applyConfig(client, newConfig); err != nil {
		log.Printf("ERROR: Failed to update the running router: %v", err)
		return err
	}

	r.Config = newConfig

	// Update the configuration file (skip on Kubernetes; config is read-only from ConfigMap)
	if !config.IsKubernetesRouterMode() {
		log.Print("DEBUG: Updating router configuration file")
		configJSON := r.GetRouterConfig()
		configPath := config.GetConfigPath()
		if err := os.WriteFile(configPath, []byte(configJSON), 0644); err != nil {
			log.Printf("ERROR: Failed to write router configuration: %v", err)
			return fmt.Errorf("failed to write router configuration: %w", err)
		}
	}

	log.Print("DEBUG: Router configuration update completed successfully")
	return nil
}

// OnSSLProfilesFromDisk merges profiles (from SSL_PROFILE_PATH scan) into Config.SslProfiles,
// writes the router config file, and calls qdr ReloadSslProfile for each profile so the
// running router picks up cert rotation without restart.
func (r *Router) OnSSLProfilesFromDisk(profiles map[string]qdr.SslProfile) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Config == nil || r.Config.SslProfiles == nil {
		return
	}
	for name, profile := range profiles {
		r.Config.SslProfiles[name] = profile
	}
	// Write config file only on Pot; on Kubernetes config is read-only from ConfigMap
	if !config.IsKubernetesRouterMode() {
		configPath := config.GetConfigPath()
		configJSON := r.GetRouterConfig()
		if err := os.WriteFile(configPath, []byte(configJSON), 0644); err != nil {
			log.Printf("ERROR: Failed to write router config after SSL profile update: %v", err)
			return
		}
	}
	agentPool := qdr.NewAgentPool("amqp://localhost:5672", nil)
	client, err := agentPool.Get()
	if err != nil {
		log.Printf("ERROR: Failed to get qdr client for SSL profile reload: %v", err)
		return
	}
	defer func() { _ = client.Close() }()
	for name := range profiles {
		if err := client.ReloadSslProfile(name); err != nil {
			log.Printf("ERROR: Failed to reload SSL profile %s: %v", name, err)
		}
	}
}

func (r *Router) GetRouterConfig() string {
	config := r.Config
	configElements := [][]any{}

	// Add router metadata
	configElements = append(configElements, []any{
		"router",
		config.Metadata,
	})

	// Add SSL profiles (file paths are already absolute)
	for _, profile := range config.SslProfiles {
		configElements = append(configElements, []any{
			"sslProfile",
			profile,
		})
	}

	// Add listeners
	for _, listener := range config.Listeners {
		configElements = append(configElements, []any{
			"listener",
			listener,
		})
	}

	// Add connectors
	for _, connector := range config.Connectors {
		configElements = append(configElements, []any{
			"connector",
			connector,
		})
	}

	// Add TCP listeners
	for _, listener := range config.Bridges.TCPListeners {
		configElements = append(configElements, []any{
			"tcpListener",
			listener,
		})
	}

	// Add TCP connectors
	for _, connector := range config.Bridges.TCPConnectors {
		configElements = append(configElements, []any{
			"tcpConnector",
			connector,
		})
	}

	// Add addresses
	for _, address := range config.Addresses {
		configElements = append(configElements, []any{
			"address",
			address,
		})
	}

	// Add log configs
	for _, logConfig := range config.LogConfig {
		configElements = append(configElements, []any{
			"log",
			logConfig,
		})
	}

	// Add site config if present
	if config.SiteConfig != nil {
		configElements = append(configElements, []any{
			"site",
			*config.SiteConfig,
		})
	}

	// Marshal to JSON
	data, err := json.MarshalIndent(configElements, "", "    ")
	if err != nil {
		log.Printf("Error marshaling router config: %v", err)
		return ""
	}

	return string(data)
}

func (r *Router) StartRouter(ch chan<- error) {
	log.Print("DEBUG: Starting router with configuration")

	configPath := config.GetConfigPath()
	// On Pot we create and write initial config; on Kubernetes config is already mounted at QDROUTERD_CONF
	if !config.IsKubernetesRouterMode() {
		log.Print("DEBUG: Creating initial router configuration")
		configJSON := r.GetRouterConfig()

		log.Print("DEBUG: Ensuring configuration directory exists")
		if err := os.MkdirAll(filepath.Dir(configPath), 0755); err != nil {
			log.Printf("ERROR: Failed to create configuration directory: %v", err)
			ch <- fmt.Errorf("failed to create configuration directory: %w", err)
			return
		}

		log.Printf("DEBUG: Writing initial configuration to %s", configPath)
		if err := os.WriteFile(configPath, []byte(configJSON), 0644); err != nil {
			log.Printf("ERROR: Failed to write initial configuration: %v", err)
			ch <- fmt.Errorf("failed to write initial configuration: %w", err)
			return
		}
	}

	// Start router with QDROUTERD_CONF and QDROUTERD_CONF_TYPE so launch script uses our config file
	env := []string{
		fmt.Sprintf("QDROUTERD_CONF=%s", configPath),
		"QDROUTERD_CONF_TYPE=json",
	}
	exitChannel := make(chan error)
	log.Print("DEBUG: Starting router process")
	go exec.Run(ch, "/home/skrouterd/bin/launch.sh", []string{}, env)

	// Monitor for configuration updates
	go func() {
		for {
			select {
			case err := <-exitChannel:
				log.Printf("ERROR: Router process exited with error: %v", err)
				ch <- fmt.Errorf("router process exited with error: %w", err)
				return
			default:
				// Check for configuration updates from ioFog-agent
				time.Sleep(5 * time.Second)
			}
		}
	}()
}
