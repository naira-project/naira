package main

import (
	"errors"
	"sync"
	"testing"

	"github.com/naira-project/naira/plugins/pkg/pluginapi"
	"github.com/stretchr/testify/assert"
)

// A "ui_base_url" edit must reach "traces_url" even while collects keep failing.
func TestDegradeAppliesCurrentIdentityOverCache(t *testing.T) {
	cache := newLastGood()
	cache.record(testProject("https://langfuse.example.com"), "", pluginapi.PropertyMap{
		"project_id":   "cm0demo",
		"api_base_url": "https://langfuse.example.com",
		"trace_name":   "",
		"traces_url":   "https://langfuse.example.com/project/cm0demo/traces",
		"total_cost":   "4.5",
	})

	project := testProject("https://langfuse.example.com")
	project.UIBaseURL = "https://ui.example.com"

	assert.Equal(t, pluginapi.PropertyMap{
		"project_id":   "cm0demo",
		"api_base_url": "https://langfuse.example.com",
		"trace_name":   "",
		"traces_url":   "https://ui.example.com/project/cm0demo/traces",
		"total_cost":   "4.5",
		"stale":        "true",
		"stale_since":  "2026-09-24T12:00:00Z",
		"last_error":   "boom",
	}, cache.degrade(project, "", errors.New("boom"), testTo))
}

// Values measured on another Langfuse project must not pass as this one's.
func TestDegradeDropsCacheFromAnotherSource(t *testing.T) {
	tests := []struct {
		name       string
		apiBaseURL string
		projectID  string
		want       pluginapi.PropertyMap
	}{
		{
			name:       "project_id changed",
			apiBaseURL: "https://langfuse.example.com",
			projectID:  "cm0other",
			want: pluginapi.PropertyMap{
				"project_id":   "cm0other",
				"api_base_url": "https://langfuse.example.com",
				"trace_name":   "triage-agent",
				"traces_url":   "https://langfuse.example.com/project/cm0other/traces",
				"stale":        "true",
				"stale_since":  "2026-09-24T12:00:00Z",
				"last_error":   "second",
			},
		},
		{
			name:       "api_base_url changed",
			apiBaseURL: "https://langfuse-eu.example.com",
			projectID:  "cm0demo",
			want: pluginapi.PropertyMap{
				"project_id":   "cm0demo",
				"api_base_url": "https://langfuse-eu.example.com",
				"trace_name":   "triage-agent",
				"traces_url":   "https://langfuse-eu.example.com/project/cm0demo/traces",
				"stale":        "true",
				"stale_since":  "2026-09-24T12:00:00Z",
				"last_error":   "second",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cache := newLastGood()
			cache.record(testProject("https://langfuse.example.com"), "triage-agent", pluginapi.PropertyMap{
				"project_id":   "cm0demo",
				"api_base_url": "https://langfuse.example.com",
				"total_cost":   "4.5",
			})
			cache.degrade(testProject("https://langfuse.example.com"), "triage-agent", errors.New("first"), testFrom)

			moved := testProject(tt.apiBaseURL)
			moved.ProjectID = tt.projectID

			assert.Equal(t, tt.want, cache.degrade(moved, "triage-agent", errors.New("second"), testTo))
		})
	}
}

// A metrics node that was never read successfully has no cached metrics, but
// "stale_since" still keeps the time of its first failure across later ones.
func TestDegradeKeepsStaleSinceWithoutCache(t *testing.T) {
	cache := newLastGood()
	project := testProject("https://langfuse.example.com")

	cache.degrade(project, "", errors.New("first"), testFrom)
	properties := cache.degrade(project, "", errors.New("second"), testTo)

	assert.Equal(t, "2026-09-23T12:00:00Z", properties["stale_since"])
}

// Meaningful only under the race detector (go test -race).
func TestLastGoodConcurrentRecordAndDegrade(t *testing.T) {
	cache := newLastGood()
	project := testProject("https://langfuse.example.com")

	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() {
			cache.record(project, "", pluginapi.PropertyMap{"total_cost": "4.5"})
		})
		wg.Go(func() {
			cache.degrade(project, "", errors.New("boom"), testTo)
		})
	}
	wg.Wait()

	properties := cache.degrade(project, "", errors.New("boom"), testTo)
	assert.Equal(t, "true", properties["stale"])
}

func TestObservedNodeID(t *testing.T) {
	tests := []struct {
		name  string
		entry observesEntry
		want  string
	}{
		{
			name:  "cluster id placeholder",
			entry: observesEntry{Kind: "deployment", Path: "{cluster_id}/ns/agent"},
			want:  "cluster-uid/ns/agent",
		},
		{
			name:  "cluster id placeholder alone",
			entry: observesEntry{Kind: "cluster", Path: "{cluster_id}"},
			want:  "cluster-uid",
		},
		{
			name:  "literal path",
			entry: observesEntry{Kind: "application", Path: "litellm/agent"},
			want:  "litellm/agent",
		},
		{
			name:  "literal path with more segments",
			entry: observesEntry{Kind: "model", Path: "huggingface/org/repo"},
			want:  "huggingface/org/repo",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t,
				pluginapi.NodeID{Kind: tt.entry.Kind, Path: tt.want},
				observedNodeID("cluster-uid", tt.entry))
		})
	}
}
