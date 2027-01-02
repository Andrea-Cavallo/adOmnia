package sshstudio

import (
	"context"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
)

// statsCommand only reads; nothing stays on the server. df is limited to local disks, because a network one that
// does not answer would block it.
const statsCommand = `sh -c 'export LC_ALL=C; cat /proc/uptime /proc/loadavg; echo @@; cat /proc/stat; echo @@; cat /proc/meminfo; echo @@; cat /proc/net/dev; echo @@; df -Pkl 2>/dev/null || df -Pk /; exit 0'`

const runTimeout = 10 * time.Second

// Disk is a mounted local disk, in bytes.
type Disk struct {
	Mount string `json:"mount"`
	Size  int64  `json:"size"`
	Used  int64  `json:"used"`
}

// Stats is one reading. The CPU and network counters grow from the start of the server: the difference between
// two readings is what happened in between.
type Stats struct {
	Uptime    float64 `json:"uptime"` // seconds
	Load      string  `json:"load"`   // 1, 5 and 15 minutes
	Cores     int     `json:"cores"`
	CPUBusy   int64   `json:"cpuBusy"`
	CPUTotal  int64   `json:"cpuTotal"`
	MemTotal  int64   `json:"memTotal"`
	MemUsed   int64   `json:"memUsed"`
	SwapTotal int64   `json:"swapTotal"`
	SwapUsed  int64   `json:"swapUsed"`
	Received  int64   `json:"received"`
	Sent      int64   `json:"sent"`
	Disks     []Disk  `json:"disks"`
}

// Stats reads /proc once over the shared connection.
func (m *Manager) Stats(id string) (Stats, error) {
	text, err := m.output(id, statsCommand)
	if err != nil {
		return Stats{}, err
	}
	return parseStats(text)
}

// output runs a short command that only reads.
func (m *Manager) output(id, command string) (string, error) {
	l, err := m.full(id)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	session, err := l.client.NewSession()
	if err != nil {
		return "", err
	}
	defer func() { _ = session.Close() }() // already over after a complete reading
	defer context.AfterFunc(ctx, func() { _ = session.Close() })()
	out, err := session.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := session.Start(command); err != nil {
		return "", errors.New("this server does not allow running commands")
	}
	text, err := io.ReadAll(io.LimitReader(out, 1<<20))
	if ctx.Err() != nil {
		return "", errors.New("the server did not answer in time")
	}
	return string(text), err
}

func parseStats(text string) (Stats, error) {
	parts := strings.Split(text, "@@\n")
	if len(parts) != 5 || !strings.HasPrefix(parts[1], "cpu ") {
		return Stats{}, errors.New("the monitor works on Linux servers only")
	}
	s := Stats{Disks: []Disk{}}
	head := strings.Fields(parts[0])
	if len(head) >= 5 {
		s.Uptime, _ = strconv.ParseFloat(head[0], 64) // unreadable: 0
		s.Load = strings.Join(head[2:5], " ")
	}
	s.cpu(parts[1])
	s.memory(parts[2])
	s.network(parts[3])
	s.disks(parts[4])
	return s, nil
}

func number(text string) int64 {
	n, _ := strconv.ParseInt(text, 10, 64) // unreadable: 0
	return n
}

func (s *Stats) cpu(text string) {
	for line := range strings.Lines(text) {
		fields := strings.Fields(line)
		if len(fields) < 5 || !strings.HasPrefix(fields[0], "cpu") {
			continue
		}
		if fields[0] != "cpu" {
			s.Cores++
			continue
		}
		for i, value := range fields[1:min(len(fields), 9)] { // guest time, after these, is already in user
			s.CPUTotal += number(value)
			if i != 3 && i != 4 { // idle, iowait
				s.CPUBusy += number(value)
			}
		}
	}
}

func (s *Stats) memory(text string) {
	kb := map[string]int64{}
	for line := range strings.Lines(text) {
		if fields := strings.Fields(line); len(fields) >= 2 {
			kb[strings.TrimSuffix(fields[0], ":")] = number(fields[1])
		}
	}
	available, ok := kb["MemAvailable"]
	if !ok { // Linux before 3.14
		available = kb["MemFree"] + kb["Buffers"] + kb["Cached"]
	}
	s.MemTotal, s.MemUsed = kb["MemTotal"]*1024, (kb["MemTotal"]-available)*1024
	s.SwapTotal, s.SwapUsed = kb["SwapTotal"]*1024, (kb["SwapTotal"]-kb["SwapFree"])*1024
}

// network skips what would count the same traffic twice: loopback and the interfaces of containers and VMs.
func (s *Stats) network(text string) {
	virtual := []string{"lo", "veth", "docker", "br-", "virbr", "vnet", "cni", "flannel", "cali"}
	for line := range strings.Lines(text) {
		name, counters, ok := strings.Cut(line, ":")
		name = strings.TrimSpace(name)
		fields := strings.Fields(counters)
		if !ok || len(fields) < 9 || slices.ContainsFunc(virtual, func(prefix string) bool { return strings.HasPrefix(name, prefix) }) {
			continue
		}
		s.Received += number(fields[0])
		s.Sent += number(fields[8])
	}
}

// disks keeps one line per real disk: a device mounted in several places has the same free space everywhere.
func (s *Stats) disks(text string) {
	seen := map[string]bool{"tmpfs": true, "devtmpfs": true, "udev": true, "shm": true, "none": true, "efivarfs": true}
	for line := range strings.Lines(text) {
		fields := strings.Fields(line)
		if len(fields) < 6 || number(fields[1]) == 0 || seen[fields[0]] || strings.HasPrefix(fields[0], "/dev/loop") {
			continue
		}
		mount := strings.Join(fields[5:], " ")
		if strings.HasPrefix(mount, "/snap/") || (fields[0] == "overlay" && mount != "/") {
			continue
		}
		seen[fields[0]] = true
		s.Disks = append(s.Disks, Disk{Mount: mount, Size: number(fields[1]) * 1024, Used: number(fields[2]) * 1024})
	}
}
