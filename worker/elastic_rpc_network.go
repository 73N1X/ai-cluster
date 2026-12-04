package main

import (
	"ai-cluster/protocol"
	"context"
	"fmt"
	"net"
	"strconv"
	"time"
)

// Caller must own the Worker-wide admission lease and all local RPC processes.
// The map is indexed by the authorized allocation index, not GPU ordinal.
func (n *NetworkManager) startElasticRPCParticipantProxy(ctx context.Context, job *protocol.Job, nodeID string, limits protocol.ElasticComputeLimits, localPorts map[int]int) (*rpcProxy, error) {
	if err := validateElasticCUDAJobAssignment(job, nodeID, limits, time.Now()); err != nil {
		return nil, err
	}
	if job.Type != protocol.JobElasticRPCParticipant {
		return nil, fmt.Errorf("not an elastic RPC participant")
	}
	if n == nil || !validRPCPrivateAddress(n.Address) {
		return nil, fmt.Errorf("invalid elastic private network")
	}
	assignment := job.Elastic
	if len(localPorts) != len(assignment.Local) {
		return nil, fmt.Errorf("elastic local RPC port count mismatch")
	}
	routes := make(map[int]elasticRPCRoute, len(localPorts))
	for _, binding := range assignment.RPCBindings {
		port, ok := localPorts[binding.AllocationIndex]
		if !ok || port < 1024 || port > 65535 {
			return nil, fmt.Errorf("missing or invalid elastic local RPC port")
		}
		routes[binding.AllocationIndex] = elasticRPCRoute{Token: binding.Token, LocalAddress: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}
	}
	if _, err := prepareElasticRPCRoutes(routes); err != nil {
		return nil, err
	}
	peer, err := n.resolveJobTarget(ctx, assignment.CoordinatorID)
	if err != nil {
		return nil, err
	}
	if !validRPCPrivateAddress(peer) || peer == n.Address {
		return nil, fmt.Errorf("invalid elastic coordinator address")
	}
	listener, err := n.server.Listen("tcp", net.JoinHostPort(n.Address, strconv.Itoa(rpcPrivatePort)))
	if err != nil {
		return nil, err
	}
	scope := elasticRPCScope{JobID: job.ID, PlanSHA256: assignment.PlanSHA256}
	return newElasticRPCMux(ctx, listener, scope, routes, func(addr net.Addr) bool { return validRPCPeer(addr, peer) })
}

type elasticRPCProxyGroup struct {
	cancel  context.CancelFunc
	proxies map[int]*rpcProxy
}

func (g *elasticRPCProxyGroup) Close() {
	g.cancel()
	for _, proxy := range g.proxies {
		proxy.Close()
	}
}
func (g *elasticRPCProxyGroup) Endpoints() map[int]string {
	endpoints := make(map[int]string, len(g.proxies))
	for index, proxy := range g.proxies {
		endpoints[index] = proxy.Address()
	}
	return endpoints
}

// One local listener per remote allocation. All of one participant's
// connections reach its single private listener. Resolve each peer once.
func (n *NetworkManager) startElasticRPCCoordinatorProxies(parent context.Context, job *protocol.Job, nodeID string, limits protocol.ElasticComputeLimits) (*elasticRPCProxyGroup, error) {
	if err := validateElasticCUDAJobAssignment(job, nodeID, limits, time.Now()); err != nil {
		return nil, err
	}
	if job.Type != protocol.JobElasticInference {
		return nil, fmt.Errorf("not an elastic coordinator")
	}
	if err := parent.Err(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	g := &elasticRPCProxyGroup{cancel: cancel, proxies: make(map[int]*rpcProxy)}
	success := false
	defer func() {
		if !success {
			g.Close()
		}
	}()
	assignment := job.Elastic
	if len(assignment.RPCBindings) == 0 {
		success = true
		return g, nil
	}
	if n == nil || !validRPCPrivateAddress(n.Address) {
		return nil, fmt.Errorf("invalid elastic private network")
	}
	scope := elasticRPCScope{JobID: job.ID, PlanSHA256: assignment.PlanSHA256}
	peers, owners := make(map[string]string), make(map[string]string)
	for _, binding := range assignment.RPCBindings {
		allocation := assignment.Plan.Allocations[binding.AllocationIndex]
		peer, ok := peers[allocation.WorkerID]
		if !ok {
			var err error
			peer, err = n.resolveJobTarget(ctx, allocation.WorkerID)
			if err != nil {
				return nil, err
			}
			if !validRPCPrivateAddress(peer) || peer == n.Address {
				return nil, fmt.Errorf("invalid elastic participant address")
			}
			if owner, exists := owners[peer]; exists && owner != allocation.WorkerID {
				return nil, fmt.Errorf("duplicate elastic participant address")
			}
			peers[allocation.WorkerID] = peer
			owners[peer] = allocation.WorkerID
		}
		endpoint := net.JoinHostPort(peer, strconv.Itoa(rpcPrivatePort))
		proxy, err := newElasticRPCClientProxy(ctx, scope, binding.AllocationIndex, binding.Token, func(ctx context.Context) (net.Conn, error) { return n.server.Dial(ctx, "tcp", endpoint) })
		if err != nil {
			return nil, err
		}
		g.proxies[binding.AllocationIndex] = proxy
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Ensure the ordered CUDA layout can consume these exact local endpoints.
	if _, err := buildElasticCUDAExecutionInputs(assignment.Plan, limits, g.Endpoints()); err != nil {
		return nil, err
	}
	success = true
	return g, nil
}
