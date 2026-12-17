// Package k3s provides a Gnomock Preset for lightweight kubernetes (k3s). This
// preset by no means should be used in any kind of deployment, and no other
// presets are supposed to be deployed in it. The goal of this preset is to
// allow easier testing of Kubernetes automation tools.
//
// This preset uses the `docker.io/rancher/k3s` image on Docker Hub as described
// by the [K3s documentation](https://docs.k3s.io/advanced#running-k3s-in-docker.)
//
// > ```bash
// > $ docker run \
// > --privileged \
// > --name k3s-server-1 \
// > --hostname k3s-server-1 \
// > -p 6443:6443 \
// > -d rancher/k3s:v1.37.2-k3s1 \
// > server
// > ```
//
// Please make sure to pick a version here:
// https://hub.docker.com/r/rancher/k3s/tags. The default is v1.37.2-k3s1;
// v1.35, v1.36 and v1.37 are tested.
//
// Kubernetes 1.35 and newer (including the default version) refuse to run on
// hosts that use cgroup v1, so this preset needs a cgroup v2 Docker host. On a
// cgroup v1 host, add "--kubelet-arg=fail-cgroupv1=false" to the
// K3sServerFlags field of the preset (versions 1.31 and newer accept it), or
// pick an older version.
//
// Keep in mind that k3s runs in a single docker container, meaning it might be
// limited in memory, CPU and storage. Also remember that this cluster always
// runs on a single node.
//
// To connect to this cluster, use `Config` function that can be used together
// with Kubernetes client for Go, or `ConfigBytes` that can be saved as
// `kubeconfig` file and used by `kubectl`.
package k3s

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/moby/moby/client"
	"github.com/orlangure/gnomock"
	"github.com/orlangure/gnomock/internal/registry"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

const (
	// defaultAPIPort is the default port that the K3s HTTPS Kubernetes API gets
	// served over.
	defaultAPIPort = 48443
	// defaultVersion is the default k3s version to run.
	defaultVersion = "v1.37.2-k3s1"
)

const (
	// KubeconfigPort is a port that exposes a single `/kubeconfig.yaml`
	// endpoint. It can be used to retrieve a configured kubeconfig file to use
	// to connect to this container using kubectl.
	kubeconfigPort = 48480

	// KubeConfigPortName is the name of the kubeconfig port that serves the
	// `kubeconfig.yaml`.
	KubeConfigPortName = "kubeconfig"

	// k3sManifestsDir is the directory with the K3s container where manifests
	// get automatically applied from.
	k3sManifestsDir = "/var/lib/rancher/k3s/server/manifests/"
)

// kubeconfigHttpd is a representation of the httpd manifest for k3s to
// automatically apply that will serve the k3s admin kubeconfig at
// `/kubeconfig.yaml`.
var kubeconfigHttpd = map[string]any{
	"apiVersion": "v1",
	"kind":       "Pod",
	"metadata": map[string]any{
		"name":      "kubeconfig-httpd",
		"namespace": "kube-system",
	},
	"spec": map[string]any{
		"hostNetwork": true,
		"containers": []map[string]any{
			{
				"name":  "web",
				"image": "docker.io/library/busybox:latest",
				"command": []string{
					"httpd", "-f", "-v",
					"-p", strconv.Itoa(kubeconfigPort),
				},
				"workingDir": "/var/gnomock/",
				"ports": []map[string]any{
					{
						"name":          "http",
						"containerPort": kubeconfigPort,
						"protocol":      "TCP",
					},
				},
				"volumeMounts": []map[string]any{
					{
						"name":      "kubeconfig-dir",
						"mountPath": "/var/gnomock/",
					},
				},
			},
		},
		"volumes": []map[string]any{
			{
				"name": "kubeconfig-dir",
				"hostPath": map[string]any{
					"path": "/var/gnomock/",
					"type": "Directory",
				},
			},
		},
	},
}

// kubeConfigHTTPJSONBytes is a representation of kubeconfigHttpd as a JSON
// encoded byte-array.
var kubeConfigHTTPJSONBytes []byte

// reServerAddress is a compiled regular expression that matches on the K3s
// API address to replace.
var reServerAddress *regexp.Regexp

func init() {
	registry.Register("kubernetes", func() gnomock.Preset { return &P{} })

	kubeConfigHTTPJSONBytesLocal, err := json.Marshal(kubeconfigHttpd)
	if err != nil {
		panic(err)
	}

	kubeConfigHTTPJSONBytes = kubeConfigHTTPJSONBytesLocal

	reServerAddress = regexp.MustCompile(`https://127.0.0.1:\d+`)
}

// Preset creates a new Gmomock k3s preset. This preset includes a
// k3s specific healthcheck function and default k3s image and port. Please
// note that this preset launches a privileged docker container.
//
// By default, this preset sets up k3s v1.37.2-k3s1 (defaultVersion).
func Preset(opts ...Option) gnomock.Preset {
	p := &P{}

	for _, opt := range opts {
		opt(p)
	}

	return p
}

// P is a Gnomock Preset implementation of lightweight kubernetes (k3s).
type P struct {
	Version string `json:"version"`
	// Port is the API port for K3s to listen on.
	Port int

	// UseDynamicPort instructs the preset to use a dynamic host port instead of
	// a static one.
	UseDynamicPort bool

	// K3sServerFlags are additional k3s server flags added by options.
	K3sServerFlags []string
}

// Image returns an image that should be pulled to create this container.
func (p *P) Image() string {
	return fmt.Sprintf("docker.io/rancher/k3s:%s", p.Version)
}

// Ports returns ports that should be used to access this container.
func (p *P) Ports() gnomock.NamedPorts {
	port := gnomock.TCP(p.Port)

	if !p.UseDynamicPort {
		port.HostPort = p.Port
	}

	return gnomock.NamedPorts{
		gnomock.DefaultPort: port,
		KubeConfigPortName:  gnomock.TCP(kubeconfigPort),
	}
}

// Options returns a list of options to configure this container.
func (p *P) Options() []gnomock.Option {
	p.setDefaults()

	httpdManifestB64 := base64.StdEncoding.EncodeToString(kubeConfigHTTPJSONBytes)
	httpdManifestPath := filepath.Join(k3sManifestsDir, "kubeconfig-httpd.json")
	writeHttpdManifestCmd := fmt.Sprintf(
		`mkdir -p %s && echo "%s" | base64 -d > "%s"`,
		filepath.Dir(httpdManifestPath),
		httpdManifestB64,
		httpdManifestPath,
	)

	// The server flags are passed to the shell as arguments ("$@"), not as
	// script text, so the shell never interprets them.
	script := fmt.Sprintf(
		`%s && /bin/k3s server --https-listen-port %d "$@"`,
		writeHttpdManifestCmd,
		p.Port,
	)
	args := append([]string{"-c", script, "k3s"}, serverFlagArgs(p.K3sServerFlags)...)

	opts := []gnomock.Option{
		gnomock.WithHealthCheck(p.healthcheck),
		gnomock.WithPrivileged(),
		gnomock.WithEnv("K3S_KUBECONFIG_OUTPUT=/var/gnomock/kubeconfig.yaml"),
		gnomock.WithEnv("K3S_KUBECONFIG_MODE=644"),
		gnomock.WithEntrypoint("/bin/sh", args...),
	}

	return opts
}

// serverFlagArgs splits the server flags into separate arguments on
// whitespace, like the shell did when the flags were part of the script. A
// flag and its value can be one entry ("--disable traefik") or two.
func serverFlagArgs(flags []string) []string {
	args := make([]string, 0, len(flags))

	for _, flag := range flags {
		args = append(args, strings.Fields(flag)...)
	}

	return args
}

func (p *P) healthcheck(ctx context.Context, c *gnomock.Container) (err error) {
	kubeconfig, err := Config(c)
	if err != nil {
		return fmt.Errorf("failed to get kubeconfig: %w", err)
	}

	// this is valid only for health checks, and solves a problem where
	// gnomockd performs these calls from within its own container by accessing
	// the cluster at 172.0.0.1, which is not one of the addresses in the
	// certificate
	kubeconfig.Host = c.DefaultAddress()

	client, err := kubernetes.NewForConfig(kubeconfig)
	if err != nil {
		return fmt.Errorf("failed to create kubernetes client from kubeconfig: %w", err)
	}

	nodes, err := client.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("failed to list cluster nodes: %w", err)
	}

	if len(nodes.Items) == 0 {
		return fmt.Errorf("no nodes found in cluster")
	}

	sas, err := client.CoreV1().ServiceAccounts(metav1.NamespaceDefault).List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("failed to list service accounts: %w", err)
	}

	if len(sas.Items) == 0 {
		return fmt.Errorf("no service accounts found in cluster")
	}

	return nil
}

func (p *P) setDefaults() {
	if p.Version == "" {
		p.Version = defaultVersion
	}

	if p.Port == 0 {
		p.Port = defaultAPIPort
	}
}

// ConfigBytes returns file contents of kubeconfig file that should be used to
// connect to the cluster running in the provided container.
func ConfigBytes(c *gnomock.Container) ([]byte, error) {
	cli, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		return nil, fmt.Errorf("failed to create Docker client: %w", err)
	}
	defer cli.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	configBytes, err := copyFileFromContainer(ctx, cli, c.ID, "/var/gnomock/kubeconfig.yaml")
	if err != nil {
		return nil, fmt.Errorf("failed to get kubeconfig from container: %w", err)
	}

	configBytes = reServerAddress.ReplaceAll(
		configBytes,
		[]byte("https://"+c.DefaultAddress()),
	)

	return configBytes, nil
}

func copyFileFromContainer(ctx context.Context, cli *client.Client, containerID, srcPath string) ([]byte, error) {
	reader, _, err := cli.CopyFromContainer(ctx, containerID, srcPath)
	if err != nil {
		return nil, fmt.Errorf("error copying file from container: %w", err)
	}
	defer reader.Close()

	tr := tar.NewReader(reader)
	if _, err = tr.Next(); err != nil {
		return nil, fmt.Errorf("error reading tar header: %w", err)
	}

	buf := new(bytes.Buffer)
	if _, err = io.Copy(buf, tr); err != nil {
		return nil, fmt.Errorf("error reading file content: %w", err)
	}

	return buf.Bytes(), nil
}

// Config returns `*rest.Config` instance of Kubernetes client-go package. This
// config can be used to create a new client that will work against k3s cluster
// running in the provided container.
func Config(c *gnomock.Container) (*rest.Config, error) {
	configBytes, err := ConfigBytes(c)
	if err != nil {
		return nil, fmt.Errorf("can't get kubeconfig bytes: %w", err)
	}

	kubeconfig, err := clientcmd.RESTConfigFromKubeConfig(configBytes)
	if err != nil {
		return nil, fmt.Errorf("can't create kubeconfig from bytes: %w", err)
	}

	return kubeconfig, nil
}
