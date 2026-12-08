package client

import (
	"context"

	"github.com/cvp2004/keyvee/api"
)

// NodeStatus is one node's view of the cluster, as reported by Status.
type NodeStatus struct {
	Endpoint     string
	ID           string
	Role         string // "leader", "follower", "candidate"
	Term         uint64
	Leader       string // leader's address, if the node knows it
	CommitIndex  uint64
	AppliedIndex uint64
	Err          error // set if the node didn't answer; other fields are then zero
}

// Status asks every endpoint for its view of the cluster, in endpoint order.
// It doesn't retry: a node that doesn't answer gets Err.
func (c *Client) Status(ctx context.Context) []NodeStatus {
	out := make([]NodeStatus, len(c.endpoints))
	for i, ep := range c.endpoints {
		var resp api.StatusResponse
		err := c.post(ctx, ep, rpc{api.MethodStatus, &api.StatusRequest{}, &resp})
		out[i] = NodeStatus{
			Endpoint: ep, ID: resp.ID, Role: resp.Role, Term: resp.Term, Leader: resp.Leader,
			CommitIndex: resp.CommitIndex, AppliedIndex: resp.AppliedIndex, Err: err,
		}
	}
	return out
}
