package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/naira-project/naira/catalog/internal/httpapi/mocks"
	"github.com/naira-project/naira/catalog/internal/operations"
)

type stubAuthorizer struct {
	allowed []string // relations granted on any object
	err     error
	calls   []string
}

func (s *stubAuthorizer) Check(_ context.Context, user, relation, object string) (bool, error) {
	s.calls = append(s.calls, user+" "+relation+" "+object)
	return slices.Contains(s.allowed, relation), s.err
}

func (s *stubAuthorizer) CheckRelations(_ context.Context, user, object string, relations []string) ([]string, error) {
	s.calls = append(s.calls, user+" "+strings.Join(relations, ",")+" "+object)
	if s.err != nil {
		return nil, s.err
	}
	granted := []string{}
	for _, r := range relations {
		if slices.Contains(s.allowed, r) {
			granted = append(granted, r)
		}
	}
	return granted, nil
}

func TestPluginRunsNeedCanRunPlugins(t *testing.T) {
	tests := []struct {
		name       string
		authorizer *stubAuthorizer
		wantStatus int
		wantReason string
		wantRuns   int
	}{
		{name: "allowed", authorizer: &stubAuthorizer{allowed: []string{"can_run_plugins"}}, wantStatus: http.StatusAccepted, wantRuns: 1},
		{name: "denied", authorizer: &stubAuthorizer{}, wantStatus: http.StatusForbidden, wantReason: reasonPermissionDenied},
		{name: "authorizer fails closed", authorizer: &stubAuthorizer{allowed: []string{"can_run_plugins"}, err: errors.New("store not found")}, wantStatus: http.StatusServiceUnavailable, wantReason: reasonAuthzUnavailable},
	}

	for _, tt := range tests {
		for _, path := range []string{"/v1/plugins:run", "/v1/plugins/mlflow:run"} {
			t.Run(tt.name+" "+path, func(t *testing.T) {
				tt.authorizer.calls = nil
				runner := &mocks.PluginRunnerMock{
					RunAllPluginsAsyncFunc: func(context.Context) []operations.Operation { return nil },
					RunPluginAsyncFunc: func(context.Context, string) (operations.Operation, error) {
						return operations.Operation{Name: "operations/1"}, nil
					},
				}
				router, err := NewRouter(&mocks.CatalogReaderMock{}, runner, nil, discardLogger, testKeycloak, tt.authorizer)
				require.NoError(t, err)

				rec := doRequest(t, router, http.MethodPost, path)

				assert.Equal(t, tt.wantStatus, rec.Code, rec.Body.String())
				assert.Equal(t, []string{"user:test-user can_run_plugins platform:naira"}, tt.authorizer.calls)
				assert.Equal(t, tt.wantRuns, len(runner.RunAllPluginsAsyncCalls())+len(runner.RunPluginAsyncCalls()))
				if tt.wantReason != "" {
					var body reasonedError
					require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
					assert.Equal(t, tt.wantReason, body.Reason)
					assert.NotEmpty(t, body.Error)
				}
			})
		}
	}
}

func TestReadsSkipAuthorization(t *testing.T) {
	authorizer := &stubAuthorizer{}
	router, err := NewRouter(&mocks.CatalogReaderMock{}, &mocks.PluginRunnerMock{}, nil, discardLogger, testKeycloak, authorizer)
	require.NoError(t, err)

	rec := doRequest(t, router, http.MethodGet, "/v1/plugins")

	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Empty(t, authorizer.calls)
}

func TestCheckPermissions(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		authorizer *stubAuthorizer
		wantStatus int
		wantBody   string
	}{
		{
			name:       "returns the granted subset",
			body:       `{"object":"platform:naira","relations":["can_run_plugins","can_admin"]}`,
			authorizer: &stubAuthorizer{allowed: []string{"can_run_plugins"}},
			wantStatus: http.StatusOK,
			wantBody:   `{"relations":["can_run_plugins"]}`,
		},
		{
			name:       "nothing granted",
			body:       `{"object":"platform:naira","relations":["can_run_plugins"]}`,
			authorizer: &stubAuthorizer{},
			wantStatus: http.StatusOK,
			wantBody:   `{"relations":[]}`,
		},
		{
			name:       "authorizer fails closed",
			body:       `{"object":"platform:naira","relations":["can_run_plugins"]}`,
			authorizer: &stubAuthorizer{err: errors.New("down")},
			wantStatus: http.StatusServiceUnavailable,
			wantBody:   `{"error":"authorization unavailable","reason":"AUTHZ_UNAVAILABLE"}`,
		},
		{name: "relation outside can_*", body: `{"object":"platform:naira","relations":["operator"]}`, authorizer: &stubAuthorizer{}, wantStatus: http.StatusBadRequest},
		{name: "no relations", body: `{"object":"platform:naira","relations":[]}`, authorizer: &stubAuthorizer{}, wantStatus: http.StatusBadRequest},
		{name: "object without type", body: `{"object":"naira","relations":["can_view"]}`, authorizer: &stubAuthorizer{}, wantStatus: http.StatusBadRequest},
		{name: "not JSON", body: `relations`, authorizer: &stubAuthorizer{}, wantStatus: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router, err := NewRouter(&mocks.CatalogReaderMock{}, &mocks.PluginRunnerMock{}, nil, discardLogger, testKeycloak, tt.authorizer)
			require.NoError(t, err)
			req := withAuth(httptest.NewRequest(http.MethodPost, "/v1/permissions:check", strings.NewReader(tt.body)), testBearerToken)
			rec := httptest.NewRecorder()

			router.ServeHTTP(rec, req)

			assert.Equal(t, tt.wantStatus, rec.Code, rec.Body.String())
			if tt.wantBody != "" {
				assert.JSONEq(t, tt.wantBody, rec.Body.String())
			}
			if tt.wantStatus == http.StatusBadRequest {
				assert.Empty(t, tt.authorizer.calls)
			}
		})
	}
}
