package localstack

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/orlangure/gnomock"
	"github.com/orlangure/gnomock/internal/health"
	"github.com/orlangure/gnomock/internal/registry"
	"github.com/stretchr/testify/require"
)

// TestOptions_authToken checks which LOCALSTACK_AUTH_TOKEN the container gets:
// the explicit token wins over the host's environment variable, and no
// variable is passed when neither is set.
func TestOptions_authToken(t *testing.T) {
	tests := []struct {
		name    string
		token   string
		hostEnv string
		want    []string
	}{
		{name: "none", want: nil},
		{name: "explicit", token: "explicit", want: []string{"LOCALSTACK_AUTH_TOKEN=explicit"}},
		{name: "host env", hostEnv: "from-env", want: []string{"LOCALSTACK_AUTH_TOKEN=from-env"}},
		{
			name:    "explicit wins",
			token:   "explicit",
			hostEnv: "from-env",
			want:    []string{"LOCALSTACK_AUTH_TOKEN=explicit"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(authTokenEnv, tt.hostEnv)

			p := &P{Services: []Service{S3}}
			WithAuthToken(tt.token)(p)

			o := &gnomock.Options{}
			for _, opt := range p.Options() {
				opt(o)
			}

			var got []string

			for _, env := range o.Env {
				if strings.HasPrefix(env, authTokenEnv+"=") {
					got = append(got, env)
				}
			}

			require.Equal(t, tt.want, got)
			require.Equal(t, tt.token, p.AuthToken, "the host token must not be stored in the preset")
		})
	}
}

// TestOptions_authTokenOverHTTP checks that a preset created from the
// registry, as gnomockd does for a request, never passes the server's own
// LOCALSTACK_AUTH_TOKEN to the container. Only the token of the request counts.
func TestOptions_authTokenOverHTTP(t *testing.T) {
	tests := []struct {
		name    string
		request string
		want    []string
	}{
		{name: "no token in the request", request: `{"services":["s3"]}`, want: nil},
		{
			name:    "token in the request",
			request: `{"services":["s3"],"auth_token":"from-request"}`,
			want:    []string{"LOCALSTACK_AUTH_TOKEN=from-request"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(authTokenEnv, "server-token")

			p := registry.Find("localstack")
			require.NoError(t, json.Unmarshal([]byte(tt.request), p))

			o := &gnomock.Options{}
			for _, opt := range p.Options() {
				opt(o)
			}

			var got []string

			for _, env := range o.Env {
				if strings.HasPrefix(env, authTokenEnv+"=") {
					got = append(got, env)
				}
			}

			require.Equal(t, tt.want, got)
		})
	}
}

func TestHealthPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		version string
		want    string
		wantErr bool
	}{
		{version: "4.14", want: "/_localstack/health"},
		{version: "3.8", want: "/_localstack/health"},
		{version: "2026.10", want: "/_localstack/health"},
		{version: "latest", want: "/_localstack/health"},
		{version: "4.14.0", want: "/_localstack/health"},
		{version: "1.3.0", want: "/_localstack/health"},
		{version: "1.2.0", want: "/health"},
		{version: "1.0.4", want: "/health"},
		{version: "0.14.0", want: "/health"},
		{version: "0.13.1", want: "/health"},
		{version: "0.12.2", want: "/health"},
		{version: "0.11.3", want: "/health"},
		{version: "0.11.2", wantErr: true},
		{version: "0.10.9", wantErr: true},
		// Not a plain x.y.z number: taken as a current version.
		{version: "0.13.1-arm64", want: "/_localstack/health"},
	}

	for _, tt := range tests {
		t.Run(tt.version, func(t *testing.T) {
			t.Parallel()

			got, err := (&P{Version: tt.version}).healthPath()
			if tt.wantErr {
				require.ErrorContains(t, err, "needs version 0.11.3 or newer")
				return
			}

			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

// TestHealthcheck_unsupportedVersion checks that the healthcheck of a version
// the preset can't support fails for good, instead of being retried until the
// start timeout. No request is made, so no container is needed.
func TestHealthcheck_unsupportedVersion(t *testing.T) {
	t.Parallel()

	p := &P{Version: "0.11.2"}

	err := p.healthcheck(nil)(context.Background(), &gnomock.Container{})
	require.ErrorContains(t, err, "localstack 0.11.2 is not supported")
	require.True(t, health.IsUnrecoverable(err))
}
