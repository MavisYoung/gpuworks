package dto

// ComputeContainerEntryState is what became of the ways into compute
// containers from outside, on the server that answers.
type ComputeContainerEntryState struct {
	// FromFile: the server's configuration file has the settings, which then
	// go before the policy's; they change with the file and a restart.
	FromFile bool `json:"from_file"`
	// SSH and HTTP are nil while the site has no such entry.
	SSH  *ComputeContainerDoorState `json:"ssh"`
	HTTP *ComputeContainerDoorState `json:"http"`
	// HTTPOnConsoleHost: HTTP ports have the host name the console was asked
	// under, so the page of a container can overwrite the console's sign-in
	// cookie and make its user sign in again.
	HTTPOnConsoleHost bool `json:"http_on_console_host"`
	// SuggestedSSHListen and SuggestedHTTPListen are what to offer an
	// administrator who sets the entries for the first time.
	SuggestedSSHListen  string `json:"suggested_ssh_listen"`
	SuggestedHTTPListen string `json:"suggested_http_listen"`
}

// ComputeContainerDoorState is one entry. Listening says nothing of a firewall
// on the way.
type ComputeContainerDoorState struct {
	// Host and Port are where users reach it: the first port of a pool.
	Host string `json:"host"`
	Port string `json:"port"`
	// Listening: at least one of its addresses accepts connections.
	Listening bool `json:"listening"`
	// Failures are the addresses that could not be bound.
	Failures []ComputeContainerListenFailure `json:"failures"`
}

// Why an address could not be bound (ComputeContainerListenFailure.Reason).
const (
	ListenInUse    = "in_use"
	ListenDenied   = "denied"
	ListenNotLocal = "not_local" // no address of this machine
	ListenFailed   = "failed"
)

type ComputeContainerListenFailure struct {
	Address string `json:"address"`
	Reason  string `json:"reason"`
	// Message is the system's own words.
	Message string `json:"message"`
}
