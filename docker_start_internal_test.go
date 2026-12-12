package gnomock

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

const fakeContainerID = "0123456789ab"

// fakeStartDaemon serves the endpoints startContainer uses, for one container
// whose image is already present locally. It records the removed containers.
type fakeStartDaemon struct {
	// startStatus is the response status of the container start request.
	startStatus int

	// boundPorts says whether the container reports its host ports.
	boundPorts bool

	mu      sync.Mutex
	removed []string
}

func (f *fakeStartDaemon) removedContainers() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]string(nil), f.removed...)
}

func (f *fakeStartDaemon) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	path := r.URL.Path
	containerPath := "/containers/" + fakeContainerID

	switch {
	case strings.HasSuffix(path, "/_ping"):
		w.Header().Set("Api-Version", "1.47")
	case strings.HasSuffix(path, "/images/json"):
		_, _ = w.Write([]byte(`[{"Id":"sha256:1","RepoTags":["` + testImage + `:latest"]}]`))
	case strings.HasSuffix(path, "/containers/create"):
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"Id":"` + fakeContainerID + `","Warnings":[]}`))
	case strings.HasSuffix(path, containerPath+"/start"):
		w.WriteHeader(f.startStatus)

		if f.startStatus >= http.StatusBadRequest {
			_, _ = w.Write([]byte(`{"message":"start failed"}`))
		}
	case strings.HasSuffix(path, containerPath+"/json"):
		ports := `{}`
		if f.boundPorts {
			ports = `{"80/tcp":[{"HostIp":"0.0.0.0","HostPort":"32768"}]}`
		}

		_, _ = w.Write([]byte(`{"Id":"` + fakeContainerID + `","NetworkSettings":{"Ports":` + ports + `}}`))
	case strings.HasSuffix(path, containerPath) && r.Method == http.MethodDelete:
		f.mu.Lock()
		f.removed = append(f.removed, fakeContainerID)
		f.mu.Unlock()

		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeStartDaemon) docker(t *testing.T) *docker {
	t.Helper()

	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)

	cli, err := client.New(client.WithHost("tcp://"+strings.TrimPrefix(srv.URL, "http://")), client.WithAPIVersion("1.47"))
	require.NoError(t, err)

	t.Cleanup(func() { _ = cli.Close() })

	return &docker{client: cli, log: zap.NewNop().Sugar()}
}

// TestStartContainer_failedStartIsRemoved checks that a container that was
// created but couldn't be started is removed: the caller gets no container to
// stop, and with auto cleanup disabled there is no sidecar to do it either.
func TestStartContainer_failedStartIsRemoved(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		daemon      *fakeStartDaemon
		debug       bool
		wantErr     string
		wantRemoved []string
	}{
		{
			name:        "start request fails",
			daemon:      &fakeStartDaemon{startStatus: http.StatusInternalServerError},
			wantErr:     "can't start container",
			wantRemoved: []string{fakeContainerID},
		},
		{
			name:        "network isn't ready before the deadline",
			daemon:      &fakeStartDaemon{startStatus: http.StatusNoContent},
			wantErr:     "container network isn't ready",
			wantRemoved: []string{fakeContainerID},
		},
		{
			name:    "kept in debug mode",
			daemon:  &fakeStartDaemon{startStatus: http.StatusInternalServerError},
			debug:   true,
			wantErr: "can't start container",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := tt.daemon.docker(t)
			cfg := &Options{DisableAutoCleanup: true, UseLocalImagesFirst: true, Debug: tt.debug}

			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()

			c, err := d.startContainer(ctx, testImage+":latest", DefaultTCP(80), cfg)
			require.ErrorContains(t, err, tt.wantErr)
			require.Nil(t, c)
			require.Equal(t, tt.wantRemoved, tt.daemon.removedContainers())
		})
	}
}

// TestRunContainer_sidecarWaitHonorsContext checks that a cleanup sidecar that
// isn't ready doesn't hold the start past its deadline.
func TestRunContainer_sidecarWaitHonorsContext(t *testing.T) {
	t.Parallel()

	daemon := &fakeStartDaemon{startStatus: http.StatusNoContent, boundPorts: true}
	d := daemon.docker(t)

	t.Run("sidecar never ready", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()

		done := make(chan error, 1)

		go func() {
			_, err := d.runContainer(ctx, fakeContainerID, DefaultTCP(80), make(chan string))
			done <- err
		}()

		select {
		case err := <-done:
			require.ErrorIs(t, err, context.DeadlineExceeded)
			require.ErrorContains(t, err, "container cleanup isn't ready")
		case <-time.After(10 * time.Second):
			t.Fatal("runContainer didn't return after the context deadline")
		}
	})

	t.Run("sidecar ready", func(t *testing.T) {
		t.Parallel()

		sidecarChan := make(chan string, 1)
		sidecarChan <- "sidecar"

		c, err := d.runContainer(context.Background(), fakeContainerID, DefaultTCP(80), sidecarChan)
		require.NoError(t, err)
		require.Equal(t, generateID(fakeContainerID, "sidecar"), c.ID)
		require.Equal(t, 32768, c.DefaultPort())
	})

	t.Run("no sidecar", func(t *testing.T) {
		t.Parallel()

		sidecarChan := make(chan string)
		close(sidecarChan)

		c, err := d.runContainer(context.Background(), fakeContainerID, DefaultTCP(80), sidecarChan)
		require.NoError(t, err)
		require.Equal(t, fakeContainerID, c.ID)
	})
}
