package ccnet

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"
)

// node is a packet filter with the two parent chains.
type node struct {
	rules    map[string][]string
	rules6   map[string][]string
	restored string
	restore6 string
	noIPv6   bool
	// unreadable: the node does not say whether it has IPv6.
	unreadable bool
	noDocker   bool
	fail       string
	// disorder: this many loads put a chain's last rule first.
	disorder int
	calls    []string
}

// load replaces the chains a restore input declares.
func (n *node) load(rules map[string][]string, input string) {
	for _, line := range strings.Split(input, "\n") {
		if name, ok := strings.CutPrefix(line, ":"); ok {
			rules[strings.Fields(name)[0]] = nil
		}
		if strings.HasPrefix(line, "-A ") {
			chain := strings.Fields(line)[1]
			rules[chain] = append(rules[chain], line)
		}
	}
	if n.disorder > 0 {
		n.disorder--
		in := rules["GPUWORKS-CC-IN"]
		rules["GPUWORKS-CC-IN"] = append([]string{in[len(in)-1]}, in[:len(in)-1]...)
	}
}

func (n *node) run(_ context.Context, stdin, name string, args ...string) (string, error) {
	line := name + " " + strings.Join(args, " ")
	n.calls = append(n.calls, line)
	if n.fail != "" && strings.Contains(line, n.fail) {
		return "Permission denied", errors.New("exit status 4")
	}
	switch name {
	case "iptables-restore":
		n.restored = stdin
		n.load(n.rules, stdin)
		return "", nil
	case "ip6tables-restore":
		n.restore6 = stdin
		if n.rules6 == nil {
			n.rules6 = map[string][]string{}
		}
		n.load(n.rules6, stdin)
		return "", nil
	case "sh":
		if n.noIPv6 {
			return "", nil
		}
		if n.unreadable {
			return "cat: /proc/net/if_inet6: Permission denied", errors.New("exit status 1")
		}
		return "00000000000000000000000000000001 01 80 10 80 lo\n", nil
	}
	rules := n.rules
	if name == "ip6tables" {
		if n.rules6 == nil {
			n.rules6 = map[string][]string{}
		}
		rules = n.rules6
	}
	args = args[2:] // -w 5
	switch args[0] {
	case "-n":
		if n.noDocker {
			return "No chain/target/match by that name.", errors.New("exit status 1")
		}
	case "-S":
		out := "-N " + args[1] + "\n"
		for _, r := range rules[args[1]] {
			out += r + "\n"
		}
		return out, nil
	case "-I":
		rules[args[1]] = append([]string{"-A " + args[1] + " " + strings.Join(args[3:], " ")}, rules[args[1]]...)
	case "-D":
		i := int(args[2][0]-'0') - 1
		rules[args[1]] = append(append([]string(nil), rules[args[1]][:i]...), rules[args[1]][i+1:]...)
	}
	return "", nil
}

const (
	fwdJump = "-A DOCKER-USER -i gwcc0 -j GPUWORKS-CC-FWD"
	inJump  = "-A INPUT -i gwcc0 -j GPUWORKS-CC-IN"
	topJump = "-A FORWARD -i gwcc0 -j GPUWORKS-CC-FWD"
)

func TestFilterPutsItsJumpsFirstAndLeavesOtherRulesAlone(t *testing.T) {
	n := &node{rules: map[string][]string{
		"DOCKER-USER": {"-A DOCKER-USER -s 10.0.0.0/8 -j ACCEPT", fwdJump},
		"INPUT":       {"-A INPUT -p tcp --dport 22 -j ACCEPT"},
		"FORWARD":     {"-A FORWARD -j CNI-FORWARD"},
	}}
	if err := EnsureFilter(t.Context(), n.run, Policy{}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(n.rules["DOCKER-USER"], "\n"); got != fwdJump+"\n-A DOCKER-USER -s 10.0.0.0/8 -j ACCEPT" {
		t.Fatalf("DOCKER-USER:\n%s", got)
	}
	if got := strings.Join(n.rules["INPUT"], "\n"); got != inJump+"\n-A INPUT -p tcp --dport 22 -j ACCEPT" {
		t.Fatalf("INPUT:\n%s", got)
	}
	// Ahead of CNI's chain, which accepts what a container sends.
	if got := strings.Join(n.rules["FORWARD"], "\n"); got != topJump+"\n-A FORWARD -j CNI-FORWARD" {
		t.Fatalf("FORWARD:\n%s", got)
	}
	n.calls = nil
	if err := EnsureFilter(t.Context(), n.run, Policy{}); err != nil {
		t.Fatal(err)
	}
	for _, c := range n.calls {
		if strings.Contains(c, " -I ") || strings.Contains(c, " -D ") {
			t.Fatalf("a second run changed a rule: %s", c)
		}
	}
}

func TestFilterUsesOnlyForwardWithoutDockersChain(t *testing.T) {
	n := &node{rules: map[string][]string{}, noDocker: true}
	if err := EnsureFilter(t.Context(), n.run, Policy{}); err != nil {
		t.Fatal(err)
	}
	if len(n.rules["FORWARD"]) != 1 || len(n.rules["DOCKER-USER"]) != 0 {
		t.Fatalf("rules: %v", n.rules)
	}
}

func TestFilterReportsWhatItCouldNotSet(t *testing.T) {
	n := &node{rules: map[string][]string{}, fail: "iptables-restore"}
	if err := EnsureFilter(t.Context(), n.run, Policy{}); !errors.Is(err, ErrNoFilter) || !strings.Contains(err.Error(), "Permission denied") {
		t.Fatalf("err = %v", err)
	}
	n.fail = "iptables -w 5 -I INPUT"
	if err := EnsureFilter(t.Context(), n.run, Policy{}); err == nil {
		t.Fatal("a jump that was not added is not an error")
	}
}

func TestAFilterLoadedInAnotherOrderIsLoadedAgain(t *testing.T) {
	n := &node{rules: map[string][]string{}, disorder: 2}
	if err := EnsureFilter(t.Context(), n.run, Policy{}); err != nil {
		t.Fatal(err)
	}
	if in := n.rules["GPUWORKS-CC-IN"]; !strings.Contains(in[len(in)-1], "REJECT") {
		t.Fatalf("INPUT chain: %v", in)
	}
	n.disorder = loadAttempts
	if err := EnsureFilter(t.Context(), n.run, Policy{}); err == nil || !strings.Contains(err.Error(), "GPUWORKS-CC-IN") {
		t.Fatalf("a chain that stays out of order: %v", err)
	}
}

// A rule that accepts or returns would open the forward chain, were the order
// of its rules ever another than the one written.
func TestTheForwardChainOnlyRefuses(t *testing.T) {
	for _, rules := range []string{render(Policy{Deny: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, NodePorts: []int{8800}}), render6()} {
		got := targets(rules, forwardChain)
		if len(got) == 0 {
			t.Fatal("no rules")
		}
		for _, target := range got {
			if target != "REJECT" && target != "DROP" {
				t.Fatalf("targets = %v", got)
			}
		}
	}
}

func TestPolicyRendersDeniedNetworksAndNodePorts(t *testing.T) {
	got := render(Policy{Deny: []netip.Prefix{netip.MustParsePrefix("10.9.8.7/16"), netip.MustParsePrefix("10.9.0.0/16"), netip.MustParsePrefix("fd00::/8")},
		NodePorts: []int{8800, 443, 8800, 0}})
	want := `*filter
:GPUWORKS-CC-FWD - [0:0]
:GPUWORKS-CC-IN - [0:0]
-A GPUWORKS-CC-FWD -o gwcc0 -j REJECT --reject-with icmp-admin-prohibited
-A GPUWORKS-CC-FWD -d 169.254.0.0/16 -j REJECT --reject-with icmp-admin-prohibited
-A GPUWORKS-CC-FWD -d 100.100.100.200/32 -j REJECT --reject-with icmp-admin-prohibited
-A GPUWORKS-CC-FWD -d 10.9.0.0/16 -j REJECT --reject-with icmp-admin-prohibited
-A GPUWORKS-CC-IN -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT
-A GPUWORKS-CC-IN -p udp --dport 53 -j ACCEPT
-A GPUWORKS-CC-IN -p tcp --dport 53 -j ACCEPT
-A GPUWORKS-CC-IN -p tcp --dport 443 -j ACCEPT
-A GPUWORKS-CC-IN -p tcp --dport 8800 -j ACCEPT
-A GPUWORKS-CC-IN -j REJECT --reject-with icmp-admin-prohibited
COMMIT
`
	if got != want {
		t.Fatalf("got:\n%s", got)
	}
}

func TestNetworkThatLetsContainersTalkIsRefused(t *testing.T) {
	answers := map[string]string{}
	created := 0
	run := func(_ context.Context, _, name string, args ...string) (string, error) {
		if name == "ip" {
			return "", nil
		}
		if args[1] == "create" {
			created++
			return "", nil
		}
		if a, ok := answers["inspect"]; ok {
			return a, nil
		}
		return "no such network", errors.New("exit status 1")
	}
	if err := EnsureNetwork(t.Context(), run, "docker", testPool); err != nil || created != 1 {
		t.Fatalf("err %v, created %d", err, created)
	}
	answers["inspect"] = "gwcc0|false\n"
	if err := EnsureNetwork(t.Context(), run, "docker", testPool); err != nil || created != 1 {
		t.Fatalf("err %v, created %d", err, created)
	}
	answers["inspect"] = "gwcc0|true\n"
	if err := EnsureNetwork(t.Context(), run, "docker", testPool); err == nil {
		t.Fatal("a network with inter-container traffic was accepted")
	}
}

func TestIPv6FromContainersIsRefused(t *testing.T) {
	n := &node{rules: map[string][]string{}}
	if err := EnsureFilter(t.Context(), n.run, Policy{NodePorts: []int{8800}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(n.restore6, "-A GPUWORKS-CC-IN -j DROP") || !strings.Contains(n.restore6, "-A GPUWORKS-CC-FWD -j DROP") ||
		strings.Contains(n.restore6, "8800") {
		t.Fatalf("IPv6 rules:\n%s", n.restore6)
	}
	if len(n.rules6["INPUT"]) != 1 || len(n.rules6["FORWARD"]) != 1 {
		t.Fatalf("IPv6 jumps: %v", n.rules6)
	}
	// Reported where the node speaks IPv6, not where it cannot.
	n.fail = "ip6tables-restore"
	if err := EnsureFilter(t.Context(), n.run, Policy{}); !errors.Is(err, ErrNoFilter) {
		t.Fatalf("err = %v", err)
	}
	n.unreadable = true
	if err := EnsureFilter(t.Context(), n.run, Policy{}); !errors.Is(err, ErrNoFilter) {
		t.Fatalf("a node that does not say whether it has IPv6: %v", err)
	}
	n.unreadable = false
	n.noIPv6 = true
	if err := EnsureFilter(t.Context(), n.run, Policy{}); err != nil {
		t.Fatalf("without IPv6: %v", err)
	}
}
