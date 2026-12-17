package k3s_test

import (
	"strings"
	"testing"

	"github.com/orlangure/gnomock"
	"github.com/orlangure/gnomock/preset/k3s"
	"github.com/stretchr/testify/assert"
)

func TestWithVersion(t *testing.T) {
	tests := []struct {
		inVersion          string
		expectedSetVersion string
	}{
		{"v1.17.11", "v1.17.11-k3s1"},
		{"v1.17.12", "v1.17.12-k3s1"},
		{"v1.17.13", "v1.17.13-k3s1"},
		{"v1.17.2", "v1.17.2-k3s1"},
		{"v1.17.3", "v1.17.3-k3s1"},
		{"v1.17.4", "v1.17.4-k3s1"},
		{"v1.17.5", "v1.17.5-k3s1"},
		{"v1.17.6", "v1.17.6-k3s1"},
		{"v1.17.7", "v1.17.7-k3s1"},
		{"v1.17.9", "v1.17.9-k3s1"},
		{"v1.18.10", "v1.18.10-k3s1"},
		{"v1.18.2", "v1.18.2-k3s1"},
		{"v1.18.3", "v1.18.3-k3s1"},
		{"v1.18.4", "v1.18.4-k3s1"},
		{"v1.18.6", "v1.18.6-k3s1"},
		{"v1.18.8", "v1.18.8-k3s1"},
		{"v1.18.9", "v1.18.9-k3s1"},
		{"v1.19.1", "v1.19.1-k3s1"},
		{"v1.19.10", "v1.19.10-k3s1"},
		{"v1.19.11", "v1.19.11-k3s1"},
		{"v1.19.12", "v1.19.12-k3s1"},
		{"v1.19.2", "v1.19.2-k3s1"},
		{"v1.19.3", "v1.19.3-k3s1"},
		{"v1.19.4", "v1.19.4-k3s1"},
		{"v1.19.5", "v1.19.5-k3s1"},
		{"v1.19.7", "v1.19.7-k3s1"},
		{"v1.19.8", "v1.19.8-k3s1"},
		{"v1.19.9", "v1.19.9-k3s1"},
		{"v1.20.2", "v1.20.2-k3s1"},
		{"v1.20.4", "v1.20.4-k3s1"},
		{"v1.20.5", "v1.20.5-k3s1"},
		{"v1.20.6", "v1.20.6-k3s1"},
		{"v1.20.7", "v1.20.7-k3s1"},
		{"v1.20.8", "v1.20.8-k3s1"},
		{"v1.21.0", "v1.21.0-k3s1"},
		{"v1.21.1", "v1.21.1-k3s1"},
		{"v1.21.2", "v1.21.2-k3s1"},
		{"latest", "latest"},
		{"v1.25.8-k3s1-amd64", "v1.25.8-k3s1-amd64"},
		{"v1.26.3-k3s1-arm64", "v1.26.3-k3s1-arm64"},
	}

	for _, tt := range tests {
		t.Run(tt.inVersion, func(t *testing.T) {
			p := k3s.Preset(k3s.WithVersion(tt.inVersion))
			assert.IsType(t, &k3s.P{}, p)

			if k3sp, ok := p.(*k3s.P); ok {
				assert.Equal(t, tt.expectedSetVersion, k3sp.Version)
			}
		})
	}
}

func TestWithVersion_disableTraefik(t *testing.T) {
	disabled := []string{"--disable=traefik"}

	tests := []struct {
		version string
		flags   []string
	}{
		// k3s got the --disable flag after v1.17.0. Older servers don't start
		// with it.
		{"v1.0.1", nil},
		{"v1.17.0", nil},
		{"v1.17.0-k3s1", nil},
		{"v1.17.2", disabled},
		{"v1.26.3-k3s1", disabled},
		{"v1.37.2-k3s1", disabled},
		{"latest", nil},
	}

	for _, tt := range tests {
		t.Run(tt.version, func(t *testing.T) {
			p, ok := k3s.Preset(k3s.WithVersion(tt.version)).(*k3s.P)
			assert.True(t, ok)
			assert.Equal(t, tt.flags, p.K3sServerFlags)
		})
	}
}

func TestServerFlagsAreArguments(t *testing.T) {
	p := &k3s.P{
		Port: 48443,
		K3sServerFlags: []string{
			"--disable=traefik",
			"--kubelet-arg fail-cgroupv1=false",
			"; touch /tmp/injected",
		},
	}

	opts := &gnomock.Options{}
	for _, opt := range p.Options() {
		opt(opts)
	}

	// /bin/sh -c <script> k3s <flags...>
	assert.GreaterOrEqual(t, len(opts.Entrypoint), 4)
	assert.Equal(t, []string{"/bin/sh", "-c"}, opts.Entrypoint[:2])

	script := opts.Entrypoint[2]
	assert.True(t, strings.HasSuffix(script, `/bin/k3s server --https-listen-port 48443 "$@"`), script)
	assert.NotContains(t, script, "traefik")
	assert.NotContains(t, script, "injected")

	// Each flag is an argument of its own, split on whitespace. The shell
	// passes them to k3s as they are, and never runs them.
	assert.Equal(t, []string{
		"k3s",
		"--disable=traefik",
		"--kubelet-arg", "fail-cgroupv1=false",
		";", "touch", "/tmp/injected",
	}, opts.Entrypoint[3:])
}
