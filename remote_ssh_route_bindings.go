package main

import "github.com/Andrea-Cavallo/adOmnia/internal/netroute"

// RouteRequests chooses where API requests, load tests, brokers and network tools connect from: the server of
// a connection, or "" for this computer. Changes arrive as "remote-ssh:route".
func (r *RemoteSSH) RouteRequests(connectionID string) error {
	return r.manager.RouteRequests(connectionID)
}

// RequestRoute is the connection requests start from, "" for this computer.
func (r *RemoteSSH) RequestRoute() string { return netroute.ID() }
