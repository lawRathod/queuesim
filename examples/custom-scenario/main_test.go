package main

import (
	"reflect"
	"testing"

	"github.com/lawRathod/queuesim/lab"
)

func init() {
	lab.Register(scenario())
}

func TestCustomScenarioRunsDeterministically(t *testing.T) {
	catalog := lab.Catalog()
	found := false
	for _, info := range catalog {
		if info.ID == scenarioID {
			found = true
			if len(info.Charts) == 0 || len(info.Series) == 0 {
				t.Fatalf("catalog entry has no charts or series")
			}
		}
	}
	if !found {
		t.Fatalf("%s is not in the catalog", scenarioID)
	}

	a, err := lab.Execute(lab.Request{Scenario: scenarioID})
	if err != nil {
		t.Fatal(err)
	}
	b, err := lab.Execute(lab.Request{Scenario: scenarioID})
	if err != nil {
		t.Fatal(err)
	}
	if a.Digest == "" {
		t.Fatal("empty digest")
	}
	if a.Digest != b.Digest {
		t.Fatalf("digest moved: %q vs %q", a.Digest, b.Digest)
	}
	if !reflect.DeepEqual(a.V, b.V) {
		t.Fatal("timelines differ for the same seed")
	}
	if len(a.T) < 2 {
		t.Fatalf("timeline has %d points", len(a.T))
	}
	for _, s := range a.Series {
		if got := len(a.V[s.Key]); got != len(a.T) {
			t.Errorf("series %q has %d values, timeline has %d", s.Key, got, len(a.T))
		}
	}
}
