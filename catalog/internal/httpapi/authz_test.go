package httpapi

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/naira-project/naira/catalog/internal/httpapi/mocks"
	"github.com/naira-project/naira/catalog/internal/operations"
)

type stubAuthorizer struct {
	allowed bool
	err     error
	calls   []string
}

func (s *stubAuthorizer) Check(_ context.Context, user, relation, object string) (bool, error) {
	s.calls = append(s.calls, user+" "+relation+" "+object)
	return s.allowed, s.err
}

func TestPluginRunsNeedCanRunPlugins(t *testing.T) {
	tests := []struct {
		name       string
		authorizer *stubAuthorizer
		wantStatus int
		wantRuns   int
	}{
		{name: "allowed", authorizer: &stubAuthorizer{allowed: true}, wantStatus: http.StatusAccepted, wantRuns: 1},
		{name: "denied", authorizer: &stubAuthorizer{}, wantStatus: http.StatusForbidden},
		{name: "authorizer fails closed", authorizer: &stubAuthorizer{allowed: true, err: errors.New("store not found")}, wantStatus: http.StatusServiceUnavailable},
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
