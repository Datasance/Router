package qdr

import "testing"

// skupper-router calls the attribute siteId and refuses a bridge with an unknown attribute.
func TestTCPEndpointSiteID(t *testing.T) {
	config, err := UnmarshalRouterConfig(`[["tcpConnector", {"name": "web-connector", "host": "192.0.2.10", "port": "80", "address": "web", "siteId": "site-a"}]]`)
	if err != nil {
		t.Fatal(err)
	}
	desired := config.Bridges.TCPConnectors["web-connector"]
	record := desired.toRecord()
	if record["siteId"] != "site-a" || len(record) != 5 {
		t.Errorf("record = %v, want siteId and no other name for it", record)
	}
	if running := asTCPEndpoint(record); !running.Equivalent(desired) {
		t.Errorf("running connector %+v differs from the desired one %+v", running, desired)
	}
}
