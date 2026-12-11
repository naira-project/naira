package connectiontest_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/naira-project/naira/catalog/internal/clusterregistry"
	"github.com/naira-project/naira/catalog/internal/clusterregistry/connectiontest"
	"github.com/naira-project/naira/catalog/internal/clusters"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/kubernetes/fake"
)

func TestKubernetesTesterDoesNotExposeInvalidKubeconfig(t *testing.T) {
	workspace := clusterregistry.Workspace{ID: "workspace-a"}
	tester := connectiontest.NewKubernetesTester(func(context.Context, clusterregistry.Workspace, string) ([]byte, error) {
		return []byte("private-invalid-kubeconfig"), nil
	})
	result := tester.ProbeConnection(t.Context(), clusterregistry.Cluster{
		Workspace: workspace,
	})
	require.Len(t, result.Checks, 2)
	assert.True(t, result.Checks[0].Passed)
	assert.Equal(t, "INVALID_CONFIG", result.Checks[1].Code)
	encoded, err := json.Marshal(result)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), "private-invalid-kubeconfig")
}

func TestConnectionUsesTargetIdentityFromSecretKubeconfig(t *testing.T) {
	// Use a dedicated client certificate to distinguish the kubeconfig identity from the caller.
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{
			CommonName: "private-reader",
		},
		NotBefore:   time.Now().Add(-time.Minute),
		NotAfter:    time.Now().Add(time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, publicKey, privateKey)
	require.NoError(t, err)
	certificate, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	key, err := x509.MarshalPKCS8PrivateKey(privateKey)
	require.NoError(t, err)
	certificatePEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key})
	for _, authentication := range []string{"token", "certificate"} {
		for _, profile := range []string{"reader", "no-services", "no-access"} {
			t.Run(authentication+"/"+profile, func(t *testing.T) {
				// Given a target that authenticates the kubeconfig identity and applies a separate permission profile.
				server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if authentication == "certificate" {
						assert.Empty(t, r.Header.Get("Authorization"))
						if !assert.NotEmpty(t, r.TLS.VerifiedChains) {
							w.WriteHeader(http.StatusUnauthorized)
							return
						}
						assert.Equal(t, der, r.TLS.PeerCertificates[0].Raw)
					} else if r.Header.Get("Authorization") != "Bearer private-reader-token" {
						t.Error("target request must use the token from the Secret kubeconfig")
						w.WriteHeader(http.StatusUnauthorized)
						return
					}
					w.Header().Set("Content-Type", "application/json")
					if profile == "no-access" && r.URL.Path != "/version" || profile == "no-services" && r.URL.Path == "/api/v1/services" {
						w.WriteHeader(http.StatusForbidden)
						_, _ = w.Write([]byte(`{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Forbidden","code":403,"message":"private-upstream-error"}`))
						return
					}
					switch r.URL.Path {
					case "/version":
						_, _ = w.Write([]byte(`{"gitVersion":"v1.36.1"}`))
					case "/api/v1/namespaces/kube-system":
						_, _ = w.Write([]byte(`{"kind":"Namespace","apiVersion":"v1","metadata":{"name":"kube-system","uid":"installation-a"}}`))
					case "/api/v1/namespaces":
						_, _ = w.Write([]byte(`{"kind":"NamespaceList","apiVersion":"v1","items":[]}`))
					case "/apis/apps/v1/deployments":
						_, _ = w.Write([]byte(`{"kind":"DeploymentList","apiVersion":"apps/v1","items":[]}`))
					case "/api/v1/services":
						_, _ = w.Write([]byte(`{"kind":"ServiceList","apiVersion":"v1","items":[]}`))
					default:
						t.Errorf("unexpected target request: %s", r.URL.Path)
						w.WriteHeader(http.StatusNotFound)
					}
				}))
				user := map[string]any{"token": "private-reader-token"}
				if authentication == "certificate" {
					pool := x509.NewCertPool()
					pool.AddCert(certificate)
					server.TLS = &tls.Config{
						ClientAuth: tls.RequireAndVerifyClientCert,
						ClientCAs:  pool,
						MinVersion: tls.VersionTLS12,
					}
					user = map[string]any{
						"client-certificate-data": base64.StdEncoding.EncodeToString(certificatePEM),
						"client-key-data":         base64.StdEncoding.EncodeToString(keyPEM),
					}
				}
				server.StartTLS()
				defer server.Close()
				kubeconfig, err := json.Marshal(map[string]any{
					"apiVersion": "v1", "kind": "Config", "current-context": "reader",
					"clusters": []any{map[string]any{"name": "target", "cluster": map[string]any{
						"server": server.URL, "certificate-authority-data": base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{
							Type:  "CERTIFICATE",
							Bytes: server.Certificate().Raw,
						})),
					}}},
					"users":    []any{map[string]any{"name": "reader", "user": user}},
					"contexts": []any{map[string]any{"name": "reader", "context": map[string]any{"cluster": "target", "user": "reader"}}},
				})
				require.NoError(t, err)
				// Given Alice's workspace, store the target identity independently of her own.
				client := fake.NewClientset()
				store := clusterregistry.NewMemoryStore()
				registry := clusterregistry.NewService(store)
				caller := clusterregistry.Caller{Issuer: "https://issuer.example.com", Subject: "alice"}
				workspace, err := registry.CreateWorkspace(t.Context(), caller, "Private workspace")
				require.NoError(t, err)
				kubeconfigs := clusters.NewManagedKubeconfigStore(client.CoreV1().Secrets("credentials"))
				clusterID := uuid.New()
				reference, err := kubeconfigs.CreateKubeconfig(t.Context(), workspace.Workspace, clusterID, kubeconfig)
				require.NoError(t, err)
				tester := connectiontest.NewKubernetesTester(kubeconfigs.LoadKubeconfig)
				cluster, err := clusterregistry.NewCluster(clusterregistry.CreateParams{
					Name:          profile,
					Workspace:     workspace.Workspace,
					CredentialRef: reference,
					Kubernetes:    clusterregistry.KubernetesConnection{APIEndpoint: server.URL, Context: "reader"},
				})
				require.NoError(t, err)
				cluster.ID = clusterID
				require.NoError(t, store.CreateCluster(t.Context(), cluster))
				service := connectiontest.NewService(registry, store, tester.ProbeConnection)

				// When Alice tests the saved registration, the probe uses the credentials from the Secret.
				result, err := service.TestConnection(t.Context(), caller, cluster.Workspace, cluster.ID)
				require.NoError(t, err)

				// Then successful authentication alone is not enough: readiness requires read permissions.
				if profile == "reader" {
					assert.Equal(t, clusterregistry.ValidationReady, result.Status)
				} else {
					assert.Equal(t, clusterregistry.ValidationFailed, result.Status)
					assert.Contains(t, result.Checks, clusterregistry.AccessCheck{
						Name:    "services",
						Code:    "FORBIDDEN",
						Message: "The supplied credential does not have the required read permission.",
					})
				}
				// Persist the same report without exposing credentials or raw upstream errors.
				stored, err := store.GetCluster(t.Context(), cluster.Workspace, cluster.ID)
				require.NoError(t, err)
				assert.Equal(t, result, *stored.LastValidation)
				encoded, err := json.Marshal(result)
				require.NoError(t, err)
				assert.NotContains(t, string(encoded), "private-reader-token")
				assert.NotContains(t, string(encoded), "private-upstream-error")
				assert.NotContains(t, string(encoded), "private-reader")
				assert.NotContains(t, string(encoded), string(keyPEM))
			})
		}
	}
}
