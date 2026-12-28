package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"melechetai/internal/store"
)

// Workers sit on an internal Docker network: the only thing they can reach
// is this process. Their web traffic goes through the forward proxy below,
// which decides per run where it may go:
//
//   - a scheduled run reaches only the sites its schedule allows;
//   - any other run reaches any public site;
//   - no run reaches a private address: the database, Redis, the host or
//     anything else on the local networks.
//
// Model calls do not pass here: they have a proxy of their own (modelProxy).
// One run may move a limited amount of data through the proxy.
//
// A worker is known by its container's address on its network.
// Workers have no network capabilities, so they cannot claim another's.

// EgressHandler is the forward proxy workers reach the internet through.
func (e *Engine) EgressHandler() http.Handler {
	p := &egressProxy{e: e, byIP: map[string]string{}, used: map[string]int64{}}
	e.egress = p
	p.transport = &http.Transport{DialContext: p.dial, ResponseHeaderTimeout: time.Minute, Proxy: nil}
	return p
}

type egressProxy struct {
	e         *Engine
	transport *http.Transport

	mu        sync.Mutex
	byIP      map[string]string // worker address -> run id
	used      map[string]int64  // run id -> bytes moved so far, both ways
	refreshed time.Time         // when Docker was last asked for the workers
}

// spend adds to what a run has moved and reports whether it is still within
// its limit. One run cannot use the platform's connection to move unlimited
// data, whatever the reason.
func (p *egressProxy) spend(runID string, n int64) bool {
	limit := p.e.cfg.EgressMaxBytes
	p.mu.Lock()
	defer p.mu.Unlock()
	p.used[runID] += n
	return limit <= 0 || p.used[runID] <= limit
}

// forget drops what the proxy remembers about a run that is over: its count
// and its worker's address, which the next run's worker may be given.
func (p *egressProxy) forget(runID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.used, runID)
	for ip, id := range p.byIP {
		if id == runID {
			delete(p.byIP, ip)
		}
	}
}

// meteredBody counts a request body against its run as it is sent.
type meteredBody struct {
	io.ReadCloser
	p     *egressProxy
	runID string
}

func (b meteredBody) Read(buf []byte) (int, error) {
	n, err := b.ReadCloser.Read(buf)
	if n > 0 && !b.p.spend(b.runID, int64(n)) {
		return 0, errors.New("this run has moved as much through the web as one run may")
	}
	return n, err
}

// metered copies src to dst, counting against the run, and stops when the
// run is over its limit.
// It reports whether it stopped because of the limit.
func (p *egressProxy) metered(dst io.Writer, src io.Reader, runID string) (overLimit bool) {
	buf := make([]byte, 32<<10)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			if !p.spend(runID, int64(n)) {
				return true
			}
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return false
			}
			if f, ok := dst.(http.Flusher); ok {
				f.Flush()
			}
		}
		if err != nil {
			return false
		}
	}
}

// errPrivate is a destination that resolves to a private address.
var errPrivate = errors.New("private address")

func (p *egressProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	run, ok := p.runFor(ctx, r.RemoteAddr)
	if !ok {
		http.Error(w, "Melechet AI: this proxy serves only running agents.", http.StatusForbidden)
		return
	}
	target := r.Host
	if r.Method != http.MethodConnect {
		if r.URL.Host == "" {
			http.Error(w, "Melechet AI: not a proxy request.", http.StatusBadRequest)
			return
		}
		target = r.URL.Host
	}
	host, port, err := net.SplitHostPort(target)
	if err != nil {
		host, port = target, "80"
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if port != "443" && port != "80" {
		p.refuse(ctx, w, run, net.JoinHostPort(host, port), "only web ports (80 and 443) can be reached")
		return
	}
	if ok, why := p.e.egressAllowed(ctx, run, host); !ok {
		p.refuse(ctx, w, run, host, why)
		return
	}
	if !p.spend(run.ID, 0) {
		p.refuse(ctx, w, run, host, fmt.Sprintf("this run has moved more than %d MB through the web, the most one run may", p.e.cfg.EgressMaxBytes>>20))
		return
	}

	if r.Method != http.MethodConnect {
		p.forward(w, r, run, host)
		return
	}
	upstream, err := p.dial(ctx, "tcp", net.JoinHostPort(host, port))
	if errors.Is(err, errPrivate) {
		p.refuse(ctx, w, run, host, "it is a private address")
		return
	}
	if err != nil {
		http.Error(w, "Melechet AI: could not reach "+host+": "+err.Error(), http.StatusBadGateway)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		upstream.Close()
		http.Error(w, "tunnels are not supported here", http.StatusInternalServerError)
		return
	}
	client, buf, err := hj.Hijack()
	if err != nil {
		upstream.Close()
		return
	}
	_, _ = client.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
	go func() {
		// Bytes the client sent after the CONNECT line, already buffered.
		if n := buf.Reader.Buffered(); n > 0 {
			b, _ := buf.Reader.Peek(n)
			_, _ = upstream.Write(b)
		}
		p.metered(upstream, client, run.ID)
		upstream.Close()
	}()
	p.metered(client, upstream, run.ID)
	client.Close()
}

// forward passes on a plain-HTTP proxy request.
func (p *egressProxy) forward(w http.ResponseWriter, r *http.Request, run store.Run, host string) {
	out := r.Clone(r.Context())
	out.RequestURI = ""
	for _, h := range []string{"Proxy-Authorization", "Proxy-Connection", "Connection", "Keep-Alive", "Te", "Trailer", "Upgrade"} {
		out.Header.Del(h)
	}
	if out.Body != nil && out.Body != http.NoBody {
		out.Body = meteredBody{out.Body, p, run.ID}
	}
	resp, err := p.transport.RoundTrip(out)
	if errors.Is(err, errPrivate) {
		p.refuse(r.Context(), w, run, host, "it is a private address")
		return
	}
	if err != nil {
		http.Error(w, "Melechet AI: could not reach "+host+": "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for k, vs := range resp.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	if p.metered(w, resp.Body, run.ID) {
		// Cut the connection, so the worker sees a broken download and not a
		// complete, shorter file.
		panic(http.ErrAbortHandler)
	}
}

// dial connects only to public addresses, and to the address it checked.
func (p *egressProxy) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		if !publicIP(ip.IP) {
			return nil, errPrivate
		}
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("%s has no address", host)
	}
	d := net.Dialer{Timeout: 15 * time.Second}
	var last error
	for _, ip := range ips {
		c, err := d.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
		if err == nil {
			return c, nil
		}
		last = err
	}
	return nil, last
}

var cgnat = net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

func publicIP(ip net.IP) bool {
	return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() || cgnat.Contains(ip))
}

// refuse answers a request the run may not make, and remembers the site on a
// scheduled run so the customer can see it and allow it.
func (p *egressProxy) refuse(ctx context.Context, w http.ResponseWriter, run store.Run, host, why string) {
	slog.Info("egress refused", "run", run.ID, "agent", run.AgentSlug, "host", host, "why", why)
	if run.ScheduleRunID != nil {
		if added, err := p.e.st.Q().AddBlockedHost(ctx, *run.ScheduleRunID, host); err == nil && added {
			p.e.hub.Activity(ctx, "schedule", run.ProjectID, "")
		}
	}
	http.Error(w, fmt.Sprintf("Melechet AI refused the connection to %s: %s.", host, why), http.StatusForbidden)
}

// runFor finds the live run whose worker has this address.
func (p *egressProxy) runFor(ctx context.Context, remote string) (store.Run, bool) {
	ip, _, err := net.SplitHostPort(remote)
	if err != nil {
		return store.Run{}, false
	}
	for try := 0; try < 2; try++ {
		if try == 1 {
			p.refresh(ctx)
		}
		p.mu.Lock()
		id := p.byIP[ip]
		p.mu.Unlock()
		if id != "" {
			if run, err := p.e.st.Q().Run(ctx, id); err == nil && run.Live() {
				return run, true
			}
		}
	}
	return store.Run{}, false
}

// refresh learns the addresses of the workers running now. Docker is asked
// without holding the lock every byte of traffic passes under, and at most
// twice a second: an address with no run behind it cannot slow the others.
func (p *egressProxy) refresh(ctx context.Context) {
	p.mu.Lock()
	recent := time.Since(p.refreshed) < 500*time.Millisecond
	if !recent {
		p.refreshed = time.Now()
	}
	p.mu.Unlock()
	if recent {
		return
	}
	containers, err := p.e.docker.ListWorkers(ctx)
	if err != nil {
		slog.Warn("egress: list workers", "err", err)
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.byIP = map[string]string{}
	for _, c := range containers {
		if c.State != "running" {
			continue
		}
		// A worker is on one network: its run's own, or the shared one.
		for _, n := range c.NetworkSettings.Networks {
			if n.IPAddress != "" {
				p.byIP[n.IPAddress] = c.Labels[runLabel]
			}
		}
	}
}

// egressAllowed says whether a run may reach a host, and why not.
func (e *Engine) egressAllowed(ctx context.Context, run store.Run, host string) (bool, string) {
	if run.ScheduleRunID == nil {
		return true, ""
	}
	q := e.st.Q()
	sr, err := q.ScheduleRun(ctx, *run.ScheduleRunID)
	if err != nil {
		return false, "its schedule run could not be found"
	}
	s, err := q.Schedule(ctx, sr.ScheduleID)
	if err != nil {
		return false, "its schedule could not be found"
	}
	if hostAllowed(host, s.AllowedHosts) {
		return true, ""
	}
	if len(s.AllowedHosts) == 0 {
		return false, fmt.Sprintf("the schedule \"%s\" allows no sites. The customer can add sites under \"Sites it may reach\" on the schedule", s.Name)
	}
	return false, fmt.Sprintf("the schedule \"%s\" allows only %s. The customer can add sites under \"Sites it may reach\" on the schedule", s.Name, strings.Join(s.AllowedHosts, ", "))
}

// hostAllowed matches a host against entries that each allow a host and its
// subdomains.
func hostAllowed(host string, allowed []string) bool {
	for _, a := range allowed {
		if host == a || strings.HasSuffix(host, "."+a) {
			return true
		}
	}
	return false
}

// internalHost is the host part of the URL workers reach this process at,
// which they must reach directly rather than through the proxy.
func internalHost(u string) string {
	if pu, err := url.Parse(u); err == nil && pu.Hostname() != "" {
		return pu.Hostname()
	}
	return u
}

// sitesSentence says in words where a work schedule's runs may go.
func sitesSentence(s store.Schedule) string {
	if len(s.AllowedHosts) == 0 {
		return "Its runs cannot reach the internet."
	}
	return "Its runs may reach only " + strings.Join(s.AllowedHosts, ", ") + "."
}
