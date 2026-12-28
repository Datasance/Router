package qdr

import "testing"

// A field that is lost here makes every update drop and reopen the connection.
func TestRunningConnectorIsUnchanged(t *testing.T) {
	desired := Connector{Name: "hub", Role: RoleEdge, Host: "192.0.2.10", Port: "45671", SslProfile: "site"}
	running := asConnector(Record{
		"name": "hub", "role": "edge", "host": "192.0.2.10", "port": "45671", "sslProfile": "site", "cost": int64(1),
	})
	changes := ConnectorsDifference(map[string]Connector{"hub": running}, &RouterConfig{
		Connectors: map[string]Connector{"hub": desired},
	}, nil)
	if !changes.Empty() {
		t.Errorf("changes = %+v, want none", changes)
	}
}
