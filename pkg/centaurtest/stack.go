// Package centaurtest runs a real Centaur Console API (api-rs, Postgres and a control-plane-only k3s) in Docker for tests.
package centaurtest

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/network"
	"github.com/testcontainers/testcontainers-go/wait"
)

// CentaurVersion is the Centaur release under test. Bump it with `make update-centaur`.
const CentaurVersion = "v2026.12.4"

const (
	apiImage      = "ghcr.io/paradigmxyz/centaur/centaur-api-rs:" + CentaurVersion
	postgresImage = "pgvector/pgvector:pg16"
	k3sImage      = "rancher/k3s:v1.33.6-k3s1"
	adminEmail    = "admin@centaur.local"
	publicURL     = "http://console.centaur.test"
)

//go:embed testdata/sandbox-crd.yaml
var sandboxCRD []byte

// Stack is a running Console. Endpoint and APIKey are what the provider needs.
type Stack struct {
	Endpoint string
	APIKey   string

	containers []testcontainers.Container
	network    *testcontainers.DockerNetwork
}

// Start brings up Postgres, a control-plane-only k3s and api-rs, then mints an admin API key.
func Start(ctx context.Context) (s *Stack, err error) {
	s = &Stack{}
	defer func() {
		if err != nil {
			err = errors.Join(err, s.Terminate(context.WithoutCancel(ctx)))
			s = nil
		}
	}()

	s.network, err = network.New(ctx)
	if err != nil {
		return s, err
	}

	_, err = s.run(ctx, testcontainers.ContainerRequest{
		Image: postgresImage,
		Env: map[string]string{
			"POSTGRES_USER":     "centaur",
			"POSTGRES_PASSWORD": "centaur",
			"POSTGRES_DB":       "centaur",
		},
		Files: []testcontainers.ContainerFile{{
			Reader:            strings.NewReader("CREATE DATABASE console;"),
			ContainerFilePath: "/docker-entrypoint-initdb.d/20-console.sql",
			FileMode:          0o644,
		}},
		WaitingFor: wait.ForLog("database system is ready to accept connections").WithOccurrence(2),
	}, "postgres")
	if err != nil {
		return s, err
	}

	k3s, err := s.run(ctx, testcontainers.ContainerRequest{
		Image: k3sImage,
		Cmd: []string{
			"server", "--disable-agent", "--tls-san", "k3s",
			"--disable=traefik,metrics-server,local-storage,coredns,servicelb,helm-controller",
		},
		HostConfigModifier: func(hc *container.HostConfig) { hc.Privileged = true },
		Files: []testcontainers.ContainerFile{{
			Reader:            bytes.NewReader(sandboxCRD),
			ContainerFilePath: "/sandbox-crd.yaml",
			FileMode:          0o644,
		}},
		WaitingFor: wait.ForExec([]string{"kubectl", "get", "--raw", "/readyz"}).
			WithPollInterval(500 * time.Millisecond).WithStartupTimeout(2 * time.Minute),
	}, "k3s")
	if err != nil {
		return s, err
	}
	for _, cmd := range [][]string{
		{"kubectl", "apply", "--server-side", "-f", "/sandbox-crd.yaml"},
		{"kubectl", "wait", "--for=condition=Established", "crd/sandboxes.agents.x-k8s.io", "--timeout=60s"},
	} {
		if err := execOK(ctx, k3s, cmd); err != nil {
			return s, err
		}
	}
	kubeconfig, err := readFile(ctx, k3s, "/etc/rancher/k3s/k3s.yaml")
	if err != nil {
		return s, err
	}
	kubeconfig = bytes.ReplaceAll(kubeconfig, []byte("https://127.0.0.1:6443"), []byte("https://k3s:6443"))

	password := randomHex(16)
	api, err := s.run(ctx, testcontainers.ContainerRequest{
		Image:        apiImage,
		ExposedPorts: []string{"8080/tcp"},
		Env: map[string]string{
			"BIND_ADDR":                                         "0.0.0.0:8080",
			"RUN_MIGRATIONS":                                    "true",
			"DATABASE_TEXT_SEARCH":                              "postgres",
			"DATABASE_URL":                                      "postgres://centaur:centaur@postgres:5432/centaur",
			"IRON_CONTROL_DATABASE_URL":                         "postgres://centaur:centaur@postgres:5432/console",
			"KUBECONFIG":                                        "/kube/config",
			"CENTAUR_JWT_SIGNING_SECRET":                        randomHex(32),
			"CONSOLE_SESSION_SECRET":                            randomHex(32),
			"CENTAUR_CONSOLE_PUBLIC_URL":                        publicURL,
			"CENTAUR_CONSOLE_AR_ENCRYPTION_PRIMARY_KEY":         randomHex(16),
			"CENTAUR_CONSOLE_AR_ENCRYPTION_KEY_DERIVATION_SALT": randomHex(16),
			"CENTAUR_CONSOLE_INITIAL_USER_EMAIL":                adminEmail,
			"CENTAUR_CONSOLE_INITIAL_USER_PASSWORD":             password,
			// Only handed to sandboxes, which never start here.
			"IRON_CONTROL_URL":            "http://127.0.0.1:1",
			"IRON_CONTROL_PROXY_SYNC_URL": "http://127.0.0.1:1",
			"WORKFLOW_DISCOVERY_URL":      "http://127.0.0.1:1",
		},
		Files: []testcontainers.ContainerFile{{
			Reader:            bytes.NewReader(kubeconfig),
			ContainerFilePath: "/kube/config",
			FileMode:          0o644,
		}},
		WaitingFor: wait.ForAll(
			wait.ForListeningPort("8080/tcp"),
			wait.ForLog("workflow discovery failed at startup"),
		).WithDeadline(2 * time.Minute),
	}, "api")
	if err != nil {
		return s, err
	}

	endpoint, err := api.PortEndpoint(ctx, "8080/tcp", "http")
	if err != nil {
		return s, err
	}
	s.Endpoint = endpoint
	s.APIKey, err = mintAPIKey(ctx, endpoint, password)
	return s, err
}

// Terminate removes the containers and the network.
func (s *Stack) Terminate(ctx context.Context) error {
	var errs []error
	for i := len(s.containers) - 1; i >= 0; i-- {
		errs = append(errs, testcontainers.TerminateContainer(s.containers[i]))
	}
	if s.network != nil {
		errs = append(errs, s.network.Remove(ctx))
	}
	return errors.Join(errs...)
}

func (s *Stack) run(ctx context.Context, req testcontainers.ContainerRequest, alias string) (testcontainers.Container, error) {
	opts := []testcontainers.ContainerCustomizer{
		testcontainers.CustomizeRequest(testcontainers.GenericContainerRequest{ContainerRequest: req}),
		network.WithNetwork([]string{alias}, s.network),
	}
	c, err := testcontainers.Run(ctx, req.Image, opts...)
	if c != nil {
		s.containers = append(s.containers, c)
	}
	if err != nil {
		return nil, fmt.Errorf("start %s: %w%s", alias, err, logTail(ctx, c))
	}
	return c, nil
}

// mintAPIKey signs in as the bootstrap admin and creates a key, as an operator would on the API Keys page.
func mintAPIKey(ctx context.Context, endpoint, password string) (string, error) {
	httpc := &http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	form := url.Values{"email": {adminEmail}, "password": {password}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/login", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	consoleHost(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := httpc.Do(req)
	if err != nil {
		return "", err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusFound || len(resp.Cookies()) == 0 {
		return "", fmt.Errorf("console sign-in: status %d", resp.StatusCode)
	}

	req, err = http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/api/v1/console/api_keys",
		strings.NewReader(`{"data":{"name":"centaurtest"}}`))
	if err != nil {
		return "", err
	}
	consoleHost(req)
	req.Header.Set("Content-Type", "application/json")
	for _, c := range resp.Cookies() {
		req.AddCookie(c)
	}
	resp, err = httpc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("create API key: status %d: %s", resp.StatusCode, body)
	}
	var out struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.Data.Token == "" {
		return "", fmt.Errorf("create API key: unexpected response: %s", body)
	}
	return out.Data.Token, nil
}

// consoleHost addresses the Console host: its pages answer only on CENTAUR_CONSOLE_PUBLIC_URL's host,
// and cookie-session writes need that exact Origin.
func consoleHost(req *http.Request) {
	req.Host = strings.TrimPrefix(publicURL, "http://")
	req.Header.Set("Origin", publicURL)
}

func execOK(ctx context.Context, c testcontainers.Container, cmd []string) error {
	code, out, err := c.Exec(ctx, cmd)
	if err != nil {
		return err
	}
	if code != 0 {
		b, _ := io.ReadAll(out)
		return fmt.Errorf("%s: exit %d: %s", strings.Join(cmd, " "), code, b)
	}
	return nil
}

func readFile(ctx context.Context, c testcontainers.Container, path string) ([]byte, error) {
	r, err := c.CopyFileFromContainer(ctx, path)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

func logTail(ctx context.Context, c testcontainers.Container) string {
	if c == nil {
		return ""
	}
	r, err := c.Logs(context.WithoutCancel(ctx))
	if err != nil {
		return ""
	}
	defer r.Close()
	b, _ := io.ReadAll(r)
	if len(b) > 4000 {
		b = b[len(b)-4000:]
	}
	return "\n" + string(b)
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
