package authz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	openfga "github.com/openfga/go-sdk"
	"github.com/openfga/go-sdk/client"
	"github.com/openfga/language/pkg/go/transformer"
)

const checkTimeout = 3 * time.Second

// OpenFGAConfig configures NewOpenFGA.
type OpenFGAConfig struct {
	// APIURL is the OpenFGA HTTP API, e.g. http://openfga.openfga:8080.
	APIURL string
	// StoreName names the store holding Naira's model and tuples.
	StoreName string
}

// OpenFGA is an Authorizer backed by one OpenFGA store and model.
type OpenFGA struct {
	client  *client.OpenFgaClient
	StoreID string
	ModelID string
}

// NewOpenFGA finds the store named cfg.StoreName, creating it if missing,
// writes the embedded model if it differs from the store's latest model, and
// returns an Authorizer pinned to that store and model.
func NewOpenFGA(ctx context.Context, cfg OpenFGAConfig) (*OpenFGA, error) {
	if cfg.APIURL == "" || cfg.StoreName == "" {
		return nil, errors.New("authz: APIURL and StoreName must not be empty")
	}

	c, err := client.NewSdkClient(&client.ClientConfiguration{ApiUrl: cfg.APIURL})
	if err != nil {
		return nil, fmt.Errorf("creating OpenFGA client: %w", err)
	}

	storeID, err := findOrCreateStore(ctx, c, cfg.StoreName)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	if err := c.SetStoreId(storeID); err != nil {
		return nil, fmt.Errorf("setting store ID: %w", err)
	}

	modelID, err := ensureModel(ctx, c)
	if err != nil {
		return nil, fmt.Errorf("model: %w", err)
	}
	if err := c.SetAuthorizationModelId(modelID); err != nil {
		return nil, fmt.Errorf("setting model ID: %w", err)
	}

	return &OpenFGA{client: c, StoreID: storeID, ModelID: modelID}, nil
}

// Check reports whether user has relation on object. Errors, including a
// store or model that no longer exists, are returned for the caller to fail
// closed on.
func (a *OpenFGA) Check(ctx context.Context, user, relation, object string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()

	resp, err := a.client.Check(ctx).Body(client.ClientCheckRequest{User: user, Relation: relation, Object: object}).Execute()
	if err != nil {
		return false, fmt.Errorf("checking %s %s %s: %w", user, relation, object, err)
	}
	return resp.GetAllowed(), nil
}

// CheckRelations returns the subset of relations user has on object, in the
// order given, from one BatchCheck. Any failed check fails the call.
func (a *OpenFGA) CheckRelations(ctx context.Context, user, object string, relations []string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()

	checks := make([]client.ClientBatchCheckItem, len(relations))
	for i, relation := range relations {
		checks[i] = client.ClientBatchCheckItem{User: user, Relation: relation, Object: object, CorrelationId: strconv.Itoa(i)}
	}
	resp, err := a.client.BatchCheck(ctx).Body(client.ClientBatchCheckRequest{Checks: checks}).Execute()
	if err != nil {
		return nil, fmt.Errorf("batch checking %s on %s: %w", user, object, err)
	}

	results := resp.GetResult()
	allowed := []string{}
	for i, relation := range relations {
		r, ok := results[strconv.Itoa(i)]
		if !ok || r.Error != nil {
			return nil, fmt.Errorf("checking %s %s %s: no result", user, relation, object)
		}
		if r.GetAllowed() {
			allowed = append(allowed, relation)
		}
	}
	return allowed, nil
}

func findOrCreateStore(ctx context.Context, c *client.OpenFgaClient, name string) (string, error) {
	stores, err := c.ListStores(ctx).Options(client.ClientListStoresOptions{Name: &name}).Execute()
	if err != nil {
		return "", fmt.Errorf("listing stores: %w", err)
	}
	for _, s := range stores.GetStores() {
		if s.GetName() == name {
			return s.GetId(), nil
		}
	}

	created, err := c.CreateStore(ctx).Body(client.ClientCreateStoreRequest{Name: name}).Execute()
	if err != nil {
		return "", fmt.Errorf("creating store %q: %w", name, err)
	}
	return created.GetId(), nil
}

func ensureModel(ctx context.Context, c *client.OpenFgaClient) (string, error) {
	want, err := embeddedModel()
	if err != nil {
		return "", fmt.Errorf("loading embedded model: %w", err)
	}

	latest, err := c.ReadLatestAuthorizationModel(ctx).Execute()
	if err != nil {
		return "", fmt.Errorf("reading latest model: %w", err)
	}
	if m := latest.AuthorizationModel; m != nil {
		got := openfga.WriteAuthorizationModelRequest{TypeDefinitions: m.TypeDefinitions, SchemaVersion: m.SchemaVersion, Conditions: m.Conditions}
		if sameModel(got, want) {
			return m.Id, nil
		}
	}

	written, err := c.WriteAuthorizationModel(ctx).Body(want).Execute()
	if err != nil {
		return "", fmt.Errorf("writing model: %w", err)
	}
	return written.GetAuthorizationModelId(), nil
}

func embeddedModel() (openfga.WriteAuthorizationModelRequest, error) {
	var m openfga.WriteAuthorizationModelRequest
	modelJSON, err := transformer.TransformDSLToJSON(modelDSL)
	if err != nil {
		return m, fmt.Errorf("parsing model: %w", err)
	}
	if err := json.Unmarshal([]byte(modelJSON), &m); err != nil {
		return m, fmt.Errorf("decoding model: %w", err)
	}
	return m, nil
}

// sameModel compares a and b in canonical DSL form: OpenFGA returns empty
// fields that the DSL transform omits.
func sameModel(a, b openfga.WriteAuthorizationModelRequest) bool {
	aDSL, errA := canonicalDSL(a)
	bDSL, errB := canonicalDSL(b)
	return errA == nil && errB == nil && aDSL == bDSL
}

func canonicalDSL(m openfga.WriteAuthorizationModelRequest) (string, error) {
	raw, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("encoding model: %w", err)
	}
	dsl, err := transformer.TransformJSONStringToDSL(string(raw))
	if err != nil {
		return "", fmt.Errorf("transforming model to DSL: %w", err)
	}
	return *dsl, nil
}
