package pinesandbox

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProjectPolicyDiscovery(t *testing.T) {
	status := 200
	body := `{"max_concurrent_computers":null,"lifecycle":null}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/project-policy" || r.Header.Get("Authorization") != "Bearer pk_test" {
			t.Error("policy discovery used wrong route or authority")
		}
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	defer server.Close()
	client, err := NewClient(ClientOptions{Endpoint: "http://pine.localhost:8080", ControlHost: strings.TrimPrefix(server.URL, "http://"), APIKey: "pk_test"})
	if err != nil {
		t.Fatal(err)
	}
	policy, err := client.ProjectPolicy(context.Background())
	if err != nil || policy.Lifecycle != nil || policy.MaxConcurrentComputers != nil {
		t.Fatalf("legacy policy: %v %v", policy, err)
	}
	body = `{"max_concurrent_computers":3,"lifecycle":{"max_idle_timeout_seconds":172800,"max_runtime_age_seconds":604800}}`
	policy, err = client.ProjectPolicy(context.Background())
	if err != nil || policy.Lifecycle.MaxIdleTimeoutSeconds != 172800 || *policy.MaxConcurrentComputers != 3 {
		t.Fatalf("enrolled policy: %v %v", policy, err)
	}
	for _, code := range []int{200, 403, 404, 503} {
		status, body = code, `{}`
		if _, err := client.ProjectPolicy(context.Background()); err == nil {
			t.Fatalf("accepted invalid policy/status %d", code)
		}
	}
}

// TestPortalRoutesJudgeRetryableLikePortalErrors: the Portal routes that return the
// transport's *APIError judge it as every Portal error is judged: the body's retryable, else
// a positive Retry-After. A load balancer's HTML 502 without Retry-After is not retryable.
func TestPortalRoutesJudgeRetryableLikePortalErrors(t *testing.T) {
	cases := []struct {
		name, body, retryAfter string
		want                   bool
	}{
		{"HTML 502", `<html>502 Bad Gateway</html>`, "", false},
		{"HTML 502 with Retry-After", `<html>502 Bad Gateway</html>`, "5", true},
		{"Portal says false", `{"type":"urn:pinesandbox:problem:internal","status":502,"retryable":false}`, "5", false},
		{"Portal says true", `{"type":"urn:pinesandbox:problem:internal","status":502,"retryable":true}`, "", true},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if tc.retryAfter != "" {
				w.Header().Set("Retry-After", tc.retryAfter)
			}
			w.WriteHeader(http.StatusBadGateway)
			fmt.Fprint(w, tc.body)
		}))
		client, err := NewClient(ClientOptions{Endpoint: "http://pine.localhost:8080", ControlHost: strings.TrimPrefix(srv.URL, "http://"), APIKey: "pk_test"})
		if err != nil {
			t.Fatal(err)
		}
		_, policyErr := client.ProjectPolicy(context.Background())
		_, diagnosticErr := client.GetDiagnostic(context.Background(), "diag_0123456789abcdef")
		srv.Close()
		for route, err := range map[string]error{"ProjectPolicy": policyErr, "GetDiagnostic": diagnosticErr} {
			if err == nil || IsRetryable(err) != tc.want {
				t.Errorf("%s %s: IsRetryable(%v) = %v, want %v", route, tc.name, err, IsRetryable(err), tc.want)
			}
		}
	}
}
