package gnomockd

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/orlangure/gnomock"
	"github.com/orlangure/gnomock/internal/errors"
	"github.com/orlangure/gnomock/internal/registry"
)

func startHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		p := registry.Find(name)

		if p == nil {
			respondWithError(w, errors.NewPresetNotFoundError(name))
			return
		}

		sr, err := decodeStartRequest(p, r.Body)
		if err != nil {
			respondWithError(w, errors.NewInvalidStartRequestError(err))
			return
		}

		started := make(chan bool)
		logWriter, allLogs := setupLogWriter(started)

		c, err := gnomock.Start(
			p,
			requestOptions(&sr.Options),
			gnomock.WithLogWriter(logWriter),
			gnomock.WithContext(r.Context()),
		)

		close(started)

		if err != nil {
			err = fmt.Errorf("%s: %w", strings.Join(<-allLogs, ";"), err)
			respondWithError(w, errors.NewStartFailedError(err, c))

			return
		}

		err = json.NewEncoder(w).Encode(c)
		if err != nil {
			respondWithError(w, errors.NewStartFailedError(err, c))
			return
		}
	}
}

type startRequest struct {
	Options gnomock.Options `json:"options"`
	Preset  gnomock.Preset  `json:"preset"`
}

// decodeStartRequest decodes a /start request body. The preset part is
// decoded into p, the registered preset of the requested type.
func decodeStartRequest(p gnomock.Preset, body io.Reader) (*startRequest, error) {
	sr := &startRequest{Preset: p}

	if err := json.NewDecoder(body).Decode(&sr); err != nil {
		return nil, err
	}

	return sr, nil
}

// requestOptions applies the options of a /start request, like
// gnomock.WithOptions, except for the options that would give an HTTP client
// root access to the Docker host:
//
//   - Privileged and HostMounts are ignored. Only Go callers can set them.
//   - CustomImage, Entrypoint, Cmd and User are ignored when the preset itself
//     runs privileged or mounts host paths (k3s does). Otherwise a request
//     could replace what runs inside that privileged container.
//
// gnomock.Start applies the preset's own options first, so they are already
// in o when this option runs.
func requestOptions(req *gnomock.Options) gnomock.Option {
	return func(o *gnomock.Options) {
		opts := *req
		opts.Privileged = false
		opts.HostMounts = nil

		if o.Privileged || len(o.HostMounts) > 0 {
			opts.CustomImage = ""
			opts.Entrypoint = nil
			opts.Cmd = nil
			opts.User = ""
		}

		gnomock.WithOptions(&opts)(o)
	}
}
