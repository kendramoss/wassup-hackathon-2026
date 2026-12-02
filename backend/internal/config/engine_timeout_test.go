package config

import (
	"testing"
	"time"
)

// #1212: the engine's primary model gets 90 s an attempt by default, not the
// shared 30 s that cut off its usual 40 s answers.
func TestEngineTimeout(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if c.EngineTimeout != 90*time.Second || c.LLMTimeout != 30*time.Second {
		t.Errorf("engine %s, shared %s", c.EngineTimeout, c.LLMTimeout)
	}
	for v, ok := range map[string]bool{"120s": true, "0s": true, "151s": false, "-1s": false} {
		_, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"ENGINE_TIMEOUT": v})))
		if (err == nil) != ok {
			t.Errorf("ENGINE_TIMEOUT=%s: err %v", v, err)
		}
	}
}

// #1263: the clarify review gets 25 s by default, so it cannot hold the
// answer back for minutes.
func TestClarifyTimeout(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if c.ClarifyTimeout != 25*time.Second {
		t.Errorf("clarify %s", c.ClarifyTimeout)
	}
	for v, ok := range map[string]bool{"10s": true, "0s": true, "151s": false, "-1s": false} {
		_, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"CLARIFY_TIMEOUT": v})))
		if (err == nil) != ok {
			t.Errorf("CLARIFY_TIMEOUT=%s: err %v", v, err)
		}
	}
}
