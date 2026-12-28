package engine

import (
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"net"
	"net/url"
)

// Each agent run gets a Docker network of its own, with two things on it: the
// worker and this orchestrator. Workers of different runs, and so of
// different people, share no network and cannot reach each other at all.
// (On one shared network, anything a worker listened on was reachable from
// every other worker.)
//
// The network is internal: it has no route to the host's networks or the
// internet. A worker reaches the model API, the platform's tools and the web
// only through this process, as before.

// runNetName is the name of a run's network. The prefix keeps the networks of
// two orchestrators on one Docker host apart, as runLabel does for containers.
func runNetName(runID string) string {
	prefix := "melechet-ai"
	if len(runLabel) > len(".run-id") {
		prefix = runLabel[:len(runLabel)-len(".run-id")]
	}
	return prefix + "-run-" + runID
}

// Network is a Docker network as the engine needs to know it.
type Network struct {
	Name   string
	Labels map[string]string
	IPAM   struct {
		Config []struct{ Subnet string }
	}
	Containers map[string]struct{ Name string }
}

// ListRunNetworks returns the run networks this orchestrator made.
func (d *Docker) ListRunNetworks(ctx context.Context) ([]Network, error) {
	filters := url.QueryEscape(`{"label":["` + runLabel + `"]}`)
	var out []Network
	err := d.call(ctx, "GET", "/networks?filters="+filters, nil, &out)
	return out, err
}

// ListNetworks returns every Docker network on the host.
func (d *Docker) ListNetworks(ctx context.Context) ([]Network, error) {
	var out []Network
	err := d.call(ctx, "GET", "/networks", nil, &out)
	return out, err
}

func (d *Docker) createNetwork(ctx context.Context, name, subnet, runID string) error {
	return d.call(ctx, "POST", "/networks/create", map[string]any{
		"Name": name, "Driver": "bridge", "Internal": true, "Labels": map[string]string{runLabel: runID},
		"IPAM": map[string]any{"Config": []map[string]string{{"Subnet": subnet}}},
	}, nil)
}

func (d *Docker) connect(ctx context.Context, network, container string, aliases []string) error {
	return d.call(ctx, "POST", "/networks/"+url.PathEscape(network)+"/connect", map[string]any{
		"Container": container, "EndpointConfig": map[string]any{"Aliases": aliases},
	}, nil)
}

func (d *Docker) removeNetwork(ctx context.Context, network, self string) {
	// Docker refuses to remove a network with anything still on it.
	_ = d.call(ctx, "POST", "/networks/"+url.PathEscape(network)+"/disconnect", map[string]any{"Container": self, "Force": true}, nil)
	if err := d.call(ctx, "DELETE", "/networks/"+url.PathEscape(network), nil, nil); err != nil {
		slog.Warn("remove run network", "network", network, "err", err)
	}
}

// runSubnetBits is the size of a run's network: a /29 has six addresses, of
// which a run uses three (the bridge, this orchestrator, the worker).
const runSubnetBits = 29

// freeSubnet picks a block for a new run network from the configured range,
// one that no existing run network uses. Docker's own allocation offers only
// about thirty networks per host; this range offers thousands.
func freeSubnet(base string, used []string) (string, error) {
	_, pool, err := net.ParseCIDR(base)
	if err != nil || pool.IP.To4() == nil {
		return "", fmt.Errorf("WORKER_SUBNETS %q is not an IPv4 range like 10.213.0.0/16", base)
	}
	ones, _ := pool.Mask.Size()
	if ones > runSubnetBits {
		return "", fmt.Errorf("WORKER_SUBNETS %q is too small: it must hold /%d blocks", base, runSubnetBits)
	}
	// A block is taken when any network on this host covers any of it: a
	// run network of this orchestrator, of another one, or anything else.
	var taken []*net.IPNet
	for _, u := range used {
		if _, n, err := net.ParseCIDR(u); err == nil && n.IP.To4() != nil {
			taken = append(taken, n)
		}
	}
	start := binary.BigEndian.Uint32(pool.IP.To4())
	step := uint32(1) << (32 - runSubnetBits)
next:
	for i := uint32(0); i < uint32(1)<<(runSubnetBits-ones); i++ {
		ip := make(net.IP, 4)
		binary.BigEndian.PutUint32(ip, start+i*step)
		last := make(net.IP, 4)
		binary.BigEndian.PutUint32(last, start+i*step+step-1)
		for _, n := range taken {
			if n.Contains(ip) || n.Contains(last) {
				continue next
			}
		}
		return fmt.Sprintf("%s/%d", ip, runSubnetBits), nil
	}
	return "", fmt.Errorf("no free network block left in %s", base)
}

// openRunNetwork makes the network for a run and puts this orchestrator on
// it, under the name workers know it by. It returns the network's name. The
// caller holds e.mu, so two runs never pick the same block.
func (e *Engine) openRunNetwork(ctx context.Context, runID string) (string, error) {
	nets, err := e.docker.ListNetworks(ctx)
	if err != nil {
		return "", err
	}
	var used []string
	for _, n := range nets {
		for _, c := range n.IPAM.Config {
			used = append(used, c.Subnet)
		}
	}
	name := runNetName(runID)
	// Docker may still refuse a block, for something this listing did not
	// show. That block is skipped, so one clash cannot stop every run.
	for attempt := 0; ; attempt++ {
		subnet, err := freeSubnet(e.cfg.WorkerSubnets, used)
		if err != nil {
			return "", err
		}
		err = e.docker.createNetwork(ctx, name, subnet, runID)
		if err == nil {
			break
		}
		if attempt >= 16 {
			return "", err
		}
		used = append(used, subnet)
	}
	if err := e.docker.connect(ctx, name, e.cfg.SelfContainer, e.selfAliases()); err != nil {
		e.docker.removeNetwork(ctx, name, e.cfg.SelfContainer)
		return "", fmt.Errorf("put the orchestrator on the run's network: %w", err)
	}
	return name, nil
}

// selfAliases are the names workers reach this process by: the host names in
// INTERNAL_URL and EGRESS_URL.
func (e *Engine) selfAliases() []string {
	aliases := []string{internalHost(e.cfg.InternalURL)}
	if h := internalHost(e.cfg.EgressURL); h != aliases[0] {
		aliases = append(aliases, h)
	}
	return aliases
}

// closeRunNetwork removes a run's network once its worker is gone.
func (e *Engine) closeRunNetwork(ctx context.Context, runID string) {
	if e.cfg.RunNetworks {
		e.docker.removeNetwork(ctx, runNetName(runID), e.cfg.SelfContainer)
	}
}

// sweepRunNetworks removes run networks left behind: their run is over and
// no worker is on them. It runs with the periodic health check.
func (e *Engine) sweepRunNetworks(ctx context.Context, live map[string]bool) {
	if !e.cfg.RunNetworks {
		return
	}
	nets, err := e.docker.ListRunNetworks(ctx)
	if err != nil {
		return
	}
	for _, n := range nets {
		if live[n.Labels[runLabel]] {
			continue
		}
		e.docker.removeNetwork(ctx, n.Name, e.cfg.SelfContainer)
	}
}
