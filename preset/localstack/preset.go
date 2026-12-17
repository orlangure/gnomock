// Package localstack provides a Gnomock Preset for localstack project
// (https://github.com/localstack/localstack). It allows to easily setup local
// AWS stack for testing
package localstack

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/orlangure/gnomock"
	"github.com/orlangure/gnomock/internal/health"
	"github.com/orlangure/gnomock/internal/registry"
)

// APIPort should be used to configure AWS SDK endpoint.
const APIPort = "api"

// defaultVersion is the last LocalStack release that runs without an auth
// token. Newer (2026.x) images need one, see WithAuthToken.
const defaultVersion = "4.14"

// authTokenEnv is the environment variable LocalStack reads its auth token
// from. The preset also falls back to it on the host, like LocalStack's own
// tooling does.
const authTokenEnv = "LOCALSTACK_AUTH_TOKEN" //nolint:gosec // variable name, not a credential

func init() {
	// Presets created from the registry serve the HTTP requests of gnomockd.
	// They take the auth token only from the request: with the server's own
	// LOCALSTACK_AUTH_TOKEN, a request that replaces the image or the command
	// could read the server's token.
	registry.Register("localstack", func() gnomock.Preset { return &P{requestTokenOnly: true} })
}

// Preset creates a new localstack preset to use with gnomock.Start. See
// package docs for a list of exposed ports and services. It is legal to not
// provide any services using WithServices options, but in such case a new
// localstack container will be useless.
//
// This Preset cannot be used with localstack images prior to 0.11.3. It is
// tested with 3.8, 4.14 and 2026.x (with an auth token), and with 0.13.1 to
// keep older pinned versions working.
func Preset(opts ...Option) gnomock.Preset {
	p := &P{}

	for _, opt := range opts {
		opt(p)
	}

	return p
}

// P is a Gnomock Preset localstack implementation.
type P struct {
	Services  []Service `json:"services"`
	S3Path    string    `json:"s3_path"`
	Version   string    `json:"version"`
	AuthToken string    `json:"auth_token"`

	// requestTokenOnly disables the LOCALSTACK_AUTH_TOKEN fallback of
	// authToken.
	requestTokenOnly bool
}

// Image returns an image that should be pulled to create this container.
func (p *P) Image() string {
	return fmt.Sprintf("docker.io/localstack/localstack:%s", p.Version)
}

// Ports returns ports that should be used to access this container.
func (p *P) Ports() gnomock.NamedPorts {
	return gnomock.NamedPorts{
		APIPort: {Protocol: "tcp", Port: 4566},
	}
}

// Options returns a list of options to configure this container.
func (p *P) Options() []gnomock.Option {
	p.setDefaults()

	svcStrings := make([]string, len(p.Services))
	for i, svc := range p.Services {
		svcStrings[i] = string(svc)
	}

	svcEnv := strings.Join(svcStrings, ",")

	opts := []gnomock.Option{
		gnomock.WithHealthCheck(p.healthcheck(svcStrings)),
		gnomock.WithEnv("SERVICES=" + svcEnv),
		gnomock.WithInit(p.initf()),
	}

	if token := p.authToken(); token != "" {
		opts = append(opts, gnomock.WithEnv(authTokenEnv+"="+token))
	}

	return opts
}

// authToken returns the configured auth token, or the host's
// LOCALSTACK_AUTH_TOKEN when none is configured. The host value is not stored
// in the preset, so it never ends up in serialized presets. Presets that
// serve gnomockd requests don't use the host value at all.
func (p *P) authToken() string {
	if p.AuthToken != "" || p.requestTokenOnly {
		return p.AuthToken
	}

	return os.Getenv(authTokenEnv)
}

func (p *P) setDefaults() {
	if p.Version == "" {
		p.Version = defaultVersion
	}
}

func (p *P) healthcheck(services []string) gnomock.HealthcheckFunc {
	return func(ctx context.Context, c *gnomock.Container) (err error) {
		path, err := p.healthPath()
		if err != nil {
			// Waiting doesn't help: fail the start right away.
			return health.Unrecoverable(err)
		}

		addr := fmt.Sprintf("http://%s%s", c.Address(APIPort), path)

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
		if err != nil {
			return err
		}

		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}

		defer func() {
			closeErr := res.Body.Close()
			if err == nil && closeErr != nil {
				err = closeErr
			}
		}()

		var hr healthResponse

		decoder := json.NewDecoder(res.Body)

		err = decoder.Decode(&hr)
		if err != nil {
			return err
		}

		if len(hr.Services) < len(services) {
			return fmt.Errorf(
				"not enough active services: want %d got %d [%s]",
				len(services), len(hr.Services), hr.Services,
			)
		}

		for _, service := range services {
			status := hr.Services[service]
			// available status means that the service is lazy loaded on the
			// first request
			if status != "running" && status != "available" {
				return fmt.Errorf("service '%s' is not running", service)
			}
		}

		return nil
	}
}

// healthPath returns the path of the health endpoint on the API port. It
// depends on the version: LocalStack 1.3.0 moved the endpoint from /health to
// /_localstack/health. Versions before 0.11.3 served it on another port and
// are not supported. A version that isn't a plain x.y.z number, like "4.14"
// or "latest", is taken as a current one.
func (p *P) healthPath() (string, error) {
	const (
		currentPath = "/_localstack/health"
		legacyPath  = "/health"
	)

	version, ok := plainVersion(p.Version)
	if !ok {
		return currentPath, nil
	}

	major, minor, patch := version[0], version[1], version[2]

	switch {
	case major == 0 && (minor < 11 || (minor == 11 && patch < 3)):
		return "", fmt.Errorf("localstack %s is not supported: this preset needs version 0.11.3 or newer", p.Version)
	case major == 0, major == 1 && minor < 3:
		return legacyPath, nil
	default:
		return currentPath, nil
	}
}

// plainVersion returns the three numbers of an x.y.z version. ok is false
// for any other format.
func plainVersion(v string) (version [3]int, ok bool) {
	parts := strings.Split(v, ".")
	if len(parts) != len(version) {
		return version, false
	}

	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil {
			return version, false
		}

		version[i] = n
	}

	return version, true
}

type healthResponse struct {
	Services map[string]string `json:"services"`
}

func (p *P) initf() gnomock.InitFunc {
	return func(_ context.Context, c *gnomock.Container) error {
		for _, s := range p.Services {
			if s == S3 {
				err := p.initS3(c)
				if err != nil {
					return fmt.Errorf("can't init s3 storage: %w", err)
				}
			}
		}

		return nil
	}
}
