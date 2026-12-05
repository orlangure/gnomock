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
			gnomock.WithOptions(&sr.Options),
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

	dropGoOnlyOptions(&sr.Options)

	return sr, nil
}

// dropGoOnlyOptions clears the options that only Go callers can set.
// Privileged mode and host mounts give a container root access to the Docker
// host, so the server ignores them in requests. A preset that needs them
// (k3s runs privileged) sets them itself.
func dropGoOnlyOptions(o *gnomock.Options) {
	o.Privileged = false
	o.HostMounts = nil
}
