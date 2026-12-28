package api

// MethodHostCheck is what muxsy doctor asks each host: what it finds wrong
// with its own setup.
const MethodHostCheck = "host.check"
const MethodMeshStatus = "mesh.status"

type MeshStatusParams struct {
	Host string `json:"host,omitempty"`
}

type MeshStatus struct {
	Peers []MeshPeer `json:"peers"`
}

type MeshPeer struct {
	Host   string      `json:"host"`
	Routes []MeshRoute `json:"routes"`
}

type MeshRoute struct {
	Destination string `json:"destination"`
	Status      string `json:"status"`
}

// CheckProtocol is the protocol a peer needs to take host.check.
var CheckProtocol = Protocol{Major: 3, Minor: 6}

// HostCheckParams asks for this host's report alone when Local is set, else
// for every host's.
type HostCheckParams struct {
	Local bool `json:"local,omitempty"`
}

// HostCheck is host.check's result: one report per host, the called
// daemon's first.
type HostCheck struct {
	Hosts []HostReport `json:"hosts"`
}

// HostReport is what one host found. A host that could not be checked has
// no Version, and a failing AreaHost check saying why.
type HostReport struct {
	Host     string  `json:"host"`
	Version  string  `json:"version,omitempty"`
	Protocol string  `json:"protocol,omitempty"`
	Checks   []Check `json:"checks"`
}

// Check is one thing a host checked, and Subject what in its Area, such as
// an agent kind or a worktree's path.
type Check struct {
	Area    Area   `json:"area"`
	Subject string `json:"subject,omitempty"`
	Status  Health `json:"status"`
	Summary string `json:"summary"`
	// Fix is the command or edit that resolves a warning or a failure.
	Fix string `json:"fix,omitempty"`
}

// Area is what a Check is about.
type Area string

const (
	// AreaHost is reaching a host's daemon to check it at all.
	AreaHost     Area = "host"
	AreaDaemon   Area = "daemon"
	AreaConfig   Area = "config"
	AreaAgent    Area = "agent"
	AreaWorktree Area = "worktree"
	// AreaMultiplexer is the multiplexer the daemon watches, and which other
	// hosts' sessions open from this one (3.13).
	AreaMultiplexer Area = "multiplexer"
)

// Health is ok, warn (works, but something is off) or fail (something
// muxsy relies on does not work).
type Health string

const (
	HealthOK   Health = "ok"
	HealthWarn Health = "warn"
	HealthFail Health = "fail"
)
