package client

// target returns the address to try next: the known leader, or else the
// next endpoint in round-robin order.
func (c *Client) target() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.leader != "" {
		return c.leader
	}
	addr := c.endpoints[c.next%len(c.endpoints)]
	c.next++
	return addr
}

func (c *Client) setLeader(addr string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.leader = addr
}

// forgetLeader clears the known leader if it is addr, so the next attempt
// moves on to another endpoint.
func (c *Client) forgetLeader(addr string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.leader == addr {
		c.leader = ""
	}
}
