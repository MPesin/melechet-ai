package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
)

// Docker is a minimal Docker Engine API client: just what running workers needs.
type Docker struct{ http *http.Client }

func NewDocker(socket string) *Docker {
	return &Docker{http: &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
	}}}
}

func (d *Docker) call(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://docker"+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := d.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("docker %s %s: %s: %s", method, path, resp.Status, bytes.TrimSpace(data))
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

// ContainerSpec describes one worker container.
type ContainerSpec struct {
	Name, Image, Network string
	Runtime              string // an OCI runtime such as "runsc" (gVisor); empty means Docker's default
	Env                  []string
	Labels               map[string]string
	Binds                []string
	MemoryBytes          int64
	CPUs                 float64
}

func (d *Docker) Create(ctx context.Context, s ContainerSpec) (string, error) {
	body := map[string]any{
		"Image":  s.Image,
		"Env":    s.Env,
		"Labels": s.Labels,
		"HostConfig": map[string]any{
			"Binds":       s.Binds,
			"NetworkMode": s.Network,
			"Memory":      s.MemoryBytes,
			"NanoCpus":    int64(s.CPUs * 1e9),
			"PidsLimit":   1024,
			"CapDrop":     []string{"ALL"},
			"SecurityOpt": []string{"no-new-privileges"},
		},
	}
	if s.Runtime != "" {
		body["HostConfig"].(map[string]any)["Runtime"] = s.Runtime
	}
	var out struct{ Id string }
	err := d.call(ctx, "POST", "/containers/create?name="+url.QueryEscape(s.Name), body, &out)
	return out.Id, err
}

func (d *Docker) Start(ctx context.Context, id string) error {
	return d.call(ctx, "POST", "/containers/"+id+"/start", nil, nil)
}

// Wait blocks until the container exits and returns its exit code.
func (d *Docker) Wait(ctx context.Context, id string) (int, error) {
	var out struct{ StatusCode int }
	err := d.call(ctx, "POST", "/containers/"+id+"/wait", nil, &out)
	return out.StatusCode, err
}

func (d *Docker) Remove(ctx context.Context, id string) error {
	return d.call(ctx, "DELETE", "/containers/"+id+"?force=true", nil, nil)
}

// Logs returns the tail of a container's output, for diagnosing a crash.
func (d *Docker) Logs(ctx context.Context, id string) string {
	req, err := http.NewRequestWithContext(ctx, "GET", "http://docker/containers/"+id+"/logs?stderr=true&stdout=true&tail=20", nil)
	if err != nil {
		return ""
	}
	resp, err := d.http.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	// The stream is framed: 8-byte header (stream, 3 zero bytes, length) per chunk.
	var out bytes.Buffer
	for len(raw) >= 8 {
		n := int(raw[4])<<24 | int(raw[5])<<16 | int(raw[6])<<8 | int(raw[7])
		raw = raw[8:]
		if n > len(raw) {
			n = len(raw)
		}
		out.Write(raw[:n])
		raw = raw[n:]
	}
	return out.String()
}

type Container struct {
	Id              string
	State           string
	Labels          map[string]string
	NetworkSettings struct {
		Networks map[string]struct{ IPAddress string }
	}
}

// ListWorkers returns every container this platform started, running or not.
func (d *Docker) ListWorkers(ctx context.Context) ([]Container, error) {
	filters := url.QueryEscape(`{"label":["` + runLabel + `"]}`)
	var out []Container
	err := d.call(ctx, "GET", "/containers/json?all=true&filters="+filters, nil, &out)
	return out, err
}

// runLabel marks a container as a worker of this orchestrator and names its
// run. The watchdog removes labelled containers it has no live run for, so
// two orchestrators on one Docker host must use different labels (Config.
// Instance) or each would remove the other's workers.
var runLabel = "melechet-ai.run-id"
