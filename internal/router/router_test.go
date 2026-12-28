package router

import (
	"errors"
	"reflect"
	"testing"

	"github.com/eclipse-iofog/router/internal/qdr"
)

type fakeClient struct {
	profiles     map[string]qdr.SslProfile
	connectors   map[string]qdr.Connector
	bridges      qdr.BridgeConfig
	connectorErr error
	writes       int
}

func (f *fakeClient) CreateSslProfile(p qdr.SslProfile) error {
	f.profiles[p.Name] = p
	return nil
}

func (f *fakeClient) GetLocalConnectors() (map[string]qdr.Connector, error) {
	return f.connectors, nil
}

func (f *fakeClient) UpdateConnectorConfig(changes *qdr.ConnectorDifference) error {
	f.writes++
	if f.connectorErr != nil {
		return f.connectorErr
	}
	for _, c := range changes.Deleted {
		delete(f.connectors, c.Name)
	}
	for _, c := range changes.Added {
		if _, ok := f.connectors[c.Name]; ok {
			return errors.New("connector exists: " + c.Name)
		}
		if _, ok := f.profiles[c.SslProfile]; c.SslProfile != "" && !ok {
			return errors.New("no SSL profile: " + c.SslProfile)
		}
		f.connectors[c.Name] = c
	}
	return nil
}

func (f *fakeClient) GetLocalBridgeConfig() (*qdr.BridgeConfig, error) {
	return &f.bridges, nil
}

func (f *fakeClient) UpdateLocalBridgeConfig(changes *qdr.BridgeConfigDifference) error {
	for _, l := range changes.TCPListeners.Added {
		f.bridges.AddTCPListener(l)
	}
	return nil
}

func hubConnector(host string) qdr.Connector {
	return qdr.Connector{Name: "hub", Role: qdr.RoleEdge, Host: host, Port: "45671", SslProfile: "site"}
}

func newFakeClient() *fakeClient {
	running := hubConnector("192.0.2.10")
	running.Cost = 1 // the router reports its default
	return &fakeClient{
		profiles:   map[string]qdr.SslProfile{"site": {Name: "site"}},
		connectors: map[string]qdr.Connector{"hub": running},
		bridges:    qdr.NewBridgeConfig(),
	}
}

func TestApplyConfigConnectors(t *testing.T) {
	newProfile := hubConnector("192.0.2.10")
	newProfile.SslProfile = "site2"
	newRole := hubConnector("192.0.2.10")
	newRole.Role = qdr.RoleInterRouter
	newRole.Port = "55671"
	second := hubConnector("192.0.2.30")
	second.Name = "second"

	tests := []struct {
		name       string
		desired    []qdr.Connector
		wantWrites int
	}{
		{"unchanged connector keeps its connection", []qdr.Connector{hubConnector("192.0.2.10")}, 0},
		{"changed host", []qdr.Connector{hubConnector("192.0.2.20")}, 1},
		{"changed role and port", []qdr.Connector{newRole}, 1},
		{"new SSL profile", []qdr.Connector{newProfile}, 1},
		{"added connector", []qdr.Connector{hubConnector("192.0.2.10"), second}, 1},
		{"removed connector", nil, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := newFakeClient()
			desired := map[string]qdr.Connector{}
			for _, c := range tt.desired {
				desired[c.Name] = c
			}
			err := applyConfig(client, &Config{
				SslProfiles: map[string]qdr.SslProfile{"site": {Name: "site"}, "site2": {Name: "site2"}},
				Connectors:  desired,
				Bridges:     qdr.NewBridgeConfig(),
			})
			if err != nil {
				t.Fatal(err)
			}
			if client.writes != tt.wantWrites {
				t.Errorf("connector updates = %d, want %d", client.writes, tt.wantWrites)
			}
			got := map[string]qdr.Connector{}
			for name, c := range client.connectors {
				c.Cost = 0
				got[name] = c
			}
			if !reflect.DeepEqual(got, desired) {
				t.Errorf("running connectors = %+v, want %+v", got, desired)
			}
		})
	}
}

func TestApplyConfigUpdatesBridgesWhenAConnectorFails(t *testing.T) {
	client := newFakeClient()
	client.connectorErr = errors.New("refused")
	bridges := qdr.NewBridgeConfig()
	bridges.AddTCPListener(qdr.TCPEndpoint{Name: "web-listener", Port: "10024", Address: "web"})

	err := applyConfig(client, &Config{
		Connectors: map[string]qdr.Connector{"hub": hubConnector("192.0.2.20")},
		Bridges:    bridges,
	})
	if !errors.Is(err, client.connectorErr) {
		t.Errorf("error = %v, want the connector error", err)
	}
	if _, ok := client.bridges.TCPListeners["web-listener"]; !ok {
		t.Error("the TCP listener was not added")
	}
}
