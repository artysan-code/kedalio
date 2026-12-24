//go:build rehearsal

package main

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"strings"
	"time"

	"kedalio/core/online"
)

// Built with `-tags rehearsal`, `online` looks for port 443 of its address where KEDALIO_ONLINE_REHEARSAL says, a pretend
// tunnel on this computer, and says so at every check. Nobody can take that for the real thing by leaving a variable
// set: the program people install does not know it.
func init() {
	to := os.Getenv("KEDALIO_ONLINE_REHEARSAL")
	if to == "" {
		return
	}
	rehearse = func(e *onlineEnv) {
		e.rehearsal, e.poll = true, 200*time.Millisecond
		e.checker = online.Checker{
			Lookup: func(context.Context, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
			},
			Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
				if !strings.HasSuffix(addr, ":443") {
					return nil, errors.New("nothing there")
				}
				return (&net.Dialer{}).DialContext(ctx, network, to)
			},
		}
	}
}
