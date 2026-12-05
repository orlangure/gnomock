// Package postgres provides a Gnomock Preset for PostgreSQL database.
package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	_ "github.com/lib/pq" // postgres driver
	"github.com/orlangure/gnomock"
	"github.com/orlangure/gnomock/internal/registry"
)

const (
	defaultUser     = "postgres"
	defaultPassword = "password"
	defaultDatabase = "postgres"
	defaultSSLMode  = "disable"
	defaultPort     = 5432
	defaultVersion  = "18"
)

func init() {
	registry.Register("postgres", func() gnomock.Preset { return &P{} })
}

// Preset creates a new Gmomock Postgres preset. This preset includes a Postgres
// specific healthcheck function, default Postgres image and port, and allows to
// optionally set up initial state.
//
// By default, this preset uses `postgres` user with `password` password, with
// default database `postgres`. Default PostgreSQL version is 18.
func Preset(opts ...Option) gnomock.Preset {
	p := &P{}

	for _, opt := range opts {
		opt(p)
	}

	return p
}

// P is a Gnomock Preset implementation of PostgreSQL database.
type P struct {
	DB           string   `json:"db"`
	Queries      []string `json:"queries"`
	QueriesFiles []string `json:"queries_files"`
	User         string   `json:"user"`
	Password     string   `json:"password"`
	Timezone     string   `json:"timezone"`
	Version      string   `json:"version"`
}

// Image returns an image that should be pulled to create this container.
func (p *P) Image() string {
	return fmt.Sprintf("docker.io/library/postgres:%s", p.Version)
}

// Ports returns ports that should be used to access this container.
func (p *P) Ports() gnomock.NamedPorts {
	return gnomock.DefaultTCP(defaultPort)
}

// Options returns a list of options to configure this container.
func (p *P) Options() []gnomock.Option {
	p.setDefaults()

	if p.User != "" && p.Password != "" {
		q := fmt.Sprintf(
			`create user %s with superuser password '%s'`,
			p.User, p.Password,
		)

		p.Queries = append(p.Queries, q)
	}

	opts := []gnomock.Option{
		gnomock.WithHealthCheck(p.healthcheck),
		gnomock.WithEnv("POSTGRES_PASSWORD=" + defaultPassword),
		gnomock.WithInit(p.initf()),
	}

	if p.Timezone != "" {
		opts = append(opts, gnomock.WithEnv("TZ="+p.Timezone))
	}

	return opts
}

func (p *P) healthcheck(ctx context.Context, c *gnomock.Container) error {
	db, err := connect(ctx, c, defaultDatabase)
	if err != nil {
		return err
	}

	defer func() {
		_ = db.Close()
	}()

	var one int

	return db.QueryRowContext(ctx, `select 1`).Scan(&one)
}

func (p *P) initf() gnomock.InitFunc {
	return func(ctx context.Context, c *gnomock.Container) error {
		if p.DB != defaultDatabase {
			db, err := connect(ctx, c, defaultDatabase)
			if err != nil {
				return err
			}

			defer func() { _ = db.Close() }()

			_, err = db.ExecContext(ctx, "create database "+p.DB)
			if err != nil {
				isDuplicateDB := strings.Contains(err.Error(), fmt.Sprintf(`pq: database "%s" already exists`, p.DB))
				if !isDuplicateDB {
					return err
				}
			}
		}

		db, err := connect(ctx, c, p.DB)
		if err != nil {
			return err
		}

		defer func() { _ = db.Close() }()

		if err := p.executeQueries(ctx, db); err != nil {
			return fmt.Errorf("can't execute setup queries: %w", err)
		}

		return nil
	}
}

func (p *P) setDefaults() {
	if p.DB == "" {
		p.DB = defaultDatabase
	}

	if p.Version == "" {
		p.Version = defaultVersion
	}
}

func (p *P) executeQueries(ctx context.Context, db *sql.DB) error {
	if len(p.QueriesFiles) > 0 {
		for _, f := range p.QueriesFiles {
			bs, err := os.ReadFile(f) // nolint:gosec
			if err != nil {
				return fmt.Errorf("can't read queries file '%s': %w", f, err)
			}

			p.Queries = append([]string{string(bs)}, p.Queries...)
		}
	}

	for _, q := range p.Queries {
		_, err := db.ExecContext(ctx, q)
		if err != nil {
			return err
		}
	}

	return nil
}

func connect(ctx context.Context, c *gnomock.Container, db string) (*sql.DB, error) {
	connStr := fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		c.Host, c.Port(gnomock.DefaultPort),
		defaultUser, defaultPassword, db, defaultSSLMode,
	) + connectTimeout(ctx)

	conn, err := sql.Open("postgres", connStr)
	if err != nil {
		return nil, err
	}

	// The caller owns the pool only on success: closing it here stops the
	// pool's opener goroutine when the ping fails or ctx expires.
	if err := conn.PingContext(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}

	return conn, nil
}

// connectTimeout returns a connect_timeout setting that ends at the deadline
// of ctx. lib/pq honors ctx only while it dials. Without this setting, a
// server that accepts the connection and then stays silent blocks the startup
// handshake, and the caller, past gnomock's start timeout.
func connectTimeout(ctx context.Context) string {
	deadline, ok := ctx.Deadline()
	if !ok {
		return ""
	}

	// The setting takes whole seconds, and 0 means no timeout.
	seconds := max(int(math.Ceil(time.Until(deadline).Seconds())), 1)

	return fmt.Sprintf(" connect_timeout=%d", seconds)
}
