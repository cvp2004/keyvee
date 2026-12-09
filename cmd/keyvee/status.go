package main

import (
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/cvp2004/keyvee/client"
)

// printStatus writes one line per node: who it is and how far it has got.
func printStatus(w io.Writer, nodes []client.NodeStatus) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ENDPOINT\tID\tROLE\tTERM\tLEADER\tCOMMIT\tAPPLIED")
	for _, n := range nodes {
		if n.Err != nil {
			fmt.Fprintf(tw, "%s\t-\tunreachable\t-\t-\t-\t-\n", n.Endpoint)
			continue
		}
		leader := n.Leader
		if leader == "" {
			leader = "?"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%d\t%d\n",
			n.Endpoint, n.ID, n.Role, n.Term, leader, n.CommitIndex, n.AppliedIndex)
	}
	return tw.Flush()
}
