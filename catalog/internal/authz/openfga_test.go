package authz

import (
	"encoding/json"
	"os"
	"testing"

	openfga "github.com/openfga/go-sdk"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEmbeddedModel(t *testing.T) {
	m, err := embeddedModel()
	require.NoError(t, err)

	types := map[string][]string{}
	for _, td := range m.TypeDefinitions {
		types[td.Type] = nil
		for rel := range td.GetRelations() {
			types[td.Type] = append(types[td.Type], rel)
		}
	}
	assert.Contains(t, types, "user")
	assert.Contains(t, types["platform"], "can_run_plugins")
	assert.Contains(t, types["project"], "can_view")
}

func TestSameModel(t *testing.T) {
	m, err := embeddedModel()
	require.NoError(t, err)

	// As OpenFGA v1.23 returns the embedded model: empty fields made explicit.
	raw, err := os.ReadFile("testdata/stored-model.json")
	require.NoError(t, err)
	var stored openfga.WriteAuthorizationModelRequest
	require.NoError(t, json.Unmarshal(raw, &stored))
	assert.True(t, sameModel(m, stored))

	changed := m
	changed.TypeDefinitions = m.TypeDefinitions[:1]
	assert.False(t, sameModel(m, changed))
}
