package main

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	rt "github.com/eclipse-iofog/router/internal/router"
)

type refusingClient struct {
	refusals int
	calls    int
}

func (c *refusingClient) GetConfigIntoStruct(any) error {
	c.calls++
	if c.calls <= c.refusals {
		return errors.New("edgeletapi UNAUTHORIZED (401): invalid JWT token")
	}
	return nil
}

func TestUpdateConfigWaitsForEdgelet(t *testing.T) {
	var waited time.Duration
	sleep = func(pause time.Duration) { waited += pause }
	t.Cleanup(func() { sleep = time.Sleep })

	late := &refusingClient{refusals: startAttemptLimit - 1}
	if err := updateConfig(late, nil, startAttemptLimit); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if waited != 50*time.Second {
		t.Fatalf("waited %s at the start, want 50s", waited)
	}

	waited = 0
	never := &refusingClient{refusals: 100}
	if err := updateConfig(never, nil, updateAttemptLimit); err == nil {
		t.Fatal("expected an error after the last attempt")
	}
	if never.calls != updateAttemptLimit || waited != 10*time.Second {
		t.Fatalf("%d attempts in %s, want %d in 10s", never.calls, waited, updateAttemptLimit)
	}
}

func listenerConfig(names ...string) string {
	config := `[["router", {"id": "default-router", "mode": "interior"}]`
	for _, name := range names {
		config += `, ["tcpListener", {"name": "` + name + `", "port": "10024", "address": "` + name + `"}]`
	}
	return config + "]"
}

func TestConfigFileUpdater(t *testing.T) {
	var got []string
	var updateErr error
	update := configFileUpdater(listenerConfig(), func(config *rt.Config) error {
		got = append(got, strings.Join(slices.Sorted(maps.Keys(config.Bridges.TCPListeners)), ","))
		return updateErr
	})
	refused := errors.New("refused")

	steps := []struct {
		name    string
		content string
		err     error
		want    []string
	}{
		{"content the router started with", listenerConfig(), nil, nil},
		{"new service", listenerConfig("web"), nil, []string{"web"}},
		{"same content", listenerConfig("web"), nil, nil},
		{"invalid content", "[", nil, nil},
		{"failed update", listenerConfig("db", "web"), refused, []string{"db,web"}},
		{"previous content after a failed update", listenerConfig("web"), nil, []string{"web"}},
		{"deleted service", listenerConfig(), nil, []string{""}},
	}
	for _, step := range steps {
		got, updateErr = nil, step.err
		update(step.content)
		if !slices.Equal(got, step.want) {
			t.Errorf("%s: updates = %q, want %q", step.name, got, step.want)
		}
	}
}
