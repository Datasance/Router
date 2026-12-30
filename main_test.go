package main

import (
	"errors"
	"testing"
	"time"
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
