# ADR 0173: Compute containers are a native platform feature; SSH goes through one gateway; container ports are dialed inside the network namespace

Date: 2026-12-26 · Status: Accepted (product owner, 2026-12-26), being implemented

## Background

Engineers in an organization need a long-lived GPU development environment: they pick the image, their files are still there after a stop and a start, and they reach it with a browser terminal, plain `ssh` or VS Code. The platform's inference instances are driven by deployments and rebuild their container on every start, so they cannot serve this purpose.

The earlier plan made it an installable application on top of mechanisms the platform provides. Practice showed that the hard parts are all in the platform: claiming cards, quotas, storage, connections and tenants. Splitting it into an application did not reduce the platform's code; it added a layer of authorization and forwarding.

The users are mainly inside one organization. Rental platforms rely on price to make people shut machines down; inside an organization that pressure is missing, so quotas, queueing and idle reclaim are basic features.

## Decision

1. **Compute containers are a native feature.** The interface calls them "compute containers"; code and API use `compute_container`. There are three objects with independent lifetimes: the container, the data volume (`/workspace`) and the saved image. Deleting a container deletes neither of the other two.
2. **A container is created once and then only started and stopped.** The writable layer is the user's files. A stop always releases the cards. The next start prefers the original cards; when the cards change, the writable layer is committed to a node-local image and the container is created again with the new cards. The platform never recreates a lost container and never deletes a compute container that the desired state does not name.
3. **There is one ledger of cards.** A partial unique index on node and card number in the table `card_claims` guarantees one holder per card. Inference placement, the fleet card view and compute container claims all read it; creating an inference instance refuses a held card in the same transaction.
4. **One scheduler, two entrances.** "Model × count" is the default; naming a node or cards only adds a condition. The service filters and orders the candidate nodes, and the store checks the quota and claims in one transaction. The queue is first come, first served per card model; a waiter accumulates cards on one candidate node only, and other nodes stay open to later requests.
5. **Nodes are not open by default.** An administrator opens all of them, those with a label, or single ones. Only an agent running as root with docker or nerdctl is supported.
6. **Every container has CPU, memory and process limits.** CPU and memory go by the cards (8 cores and memory equal to the card's own, at least 32 GiB, by default) and are not an equal share of the node, so one request is the same size on every node; users may ask for another size within the factor administrators set. A claim adds up the memory the node has given out in its own transaction, so memory is never oversold; CPU can be shared.
7. **SSH goes through one gateway, as a jump host.** `ssh -J gw@<server>:2222 <user>@<container ID>`. The gateway authenticates with the public keys accounts registered, only forwards to the SSH server of containers the account may access, and gives no shell. The user's SSH session ends inside the container (decision 15), so the gateway cannot see its content. A public key need not be globally unique (ADR 0094): access is granted when any account that registered it may access the container.
8. **Ports are dialed inside the container's network namespace.** The agent enters it and connects to `127.0.0.1:<port>`. Nothing is published on the node, ports can be added while the container runs, and services listening only on loopback are reachable.
9. **An HTTP port is public, asks for a password or is private to its owner; public by default.** The platform does not authenticate a public port. A password belongs to one port and is checked by the gateway, for people without an account on the platform; it is separate from the container's web password, or sharing a demo port would hand over Jupyter. An administrator can turn the first two off for the whole site. User content is never served on the console's origin: with a wildcard domain each port has its own subdomain, otherwise a port pool is used. TCP ports have a pool of their own, off by default: a connection does not say who opened it, so the platform can only let everybody in, and turning public ports off closes it too. Without it, SSH forwarding does the same.
10. **Containers are on their own bridge and cannot reach each other.** With two iptables chains of its own, the agent keeps containers from the node, the cloud metadata address and the networks the site denies, lets nothing through over IPv6 (link-local addresses), and changes no other rule. The bridge takes its subnet from a range the site sets, clear of the routes the node has; the runtime never picks it. When the rules cannot be installed, that is shown as it is and not treated as isolated.
11. **Login data is mounted from a read-only directory, not passed in environment variables.** Environment variables would enter a committed image and cannot change while the container runs.
12. **Idle reclaim is on by default.** A container whose GPUs and CPU are idle for 8 hours is stopped, with a notice 30 minutes earlier, and the user can extend it. An open SSH or web connection does not count as use.
13. **Administrators have every right of a container's owner.** A site administrator may start, stop, log in to and delete every container, a tenant administrator those of the tenant. The SSH server in the container has to know them, so the public keys given to a container are its owner's and the administrators'; whether a login is allowed is decided by the gateway at each connection, by the rights held at that moment. Entering a container (a web terminal, SSH, a port opened from the console) is audited as an action of its own, `compute_containers.connect`, apart from starting and stopping; so is entering somebody else's.
14. **A deleted data volume goes to the trash first.** The node renames its directory into `.gpuworks/volumes-trash` of the same storage: nothing can mount it and its files are unchanged. It is erased at `purge_at`, 72 hours later by default; an administrator can change that, and 0 erases at once. The time is fixed and stored when the volume is deleted, so a later change of the policy never erases early what was promised to be kept. Only the server decides when to erase, which is why this is not `.gpuworks/trash`, which nodes sweep by age. A node is given a volume's ID and never a path; it refuses a path through a symbolic link, a directory with a mount inside, and a volume a container has, and it erases files only inside the trash.
15. **The first process of a container is the platform's own program, with an SSH server in it.** The node mounts the agent's own executable read-only and starts the container with it. It is static and built for the node's architecture, so it runs in any Linux image, and there is no further artifact to release. The SSH server listens only on `127.0.0.1:39022` in the container and leaves port 22 to an sshd of the image. The server derives its host key from the master secret and the container ID; it is not stored and stays the same on other cards. After an agent upgrade a running container keeps the old program until its next start. A commit restores the original image's command, so a saved image also works outside the platform.
16. **The user chooses what runs, and by default nothing does.** The program of an inference image often fills the GPU memory at once, or ends because arguments are missing; a container is a place to work in and must not stop with it. The container and SSH stay available after the program ends. When memory runs out the kernel ends the user's processes first: the container starts with `--oom-score-adj -900`, which the platform's own processes keep and the user's are set back to 0. The exit code is in the name of the first process, which the node reads from `/proc`: no command runs in the container, and nothing is stored.
17. **The size limit of a data volume is a hard one by default, made with a disk image.** Only a few file systems such as XFS have directory quotas, and an NFS client cannot set any. An ext4 image mounted through a loop device holds on every storage and grows online. In return it does not shrink and is mounted on one node at a time; a mark beside the image guarantees the latter, not a record on the server. Users can choose a directory that only counts usage instead. A volume's `format` is fixed when it is created; on the node every format implements one interface (open, limit, measure, close), so another way to limit volumes changes no other code.
18. **A move to another machine makes a container and copies to it; it does not change the node.** A container is created once (decision 2), so with another node it would have to be created again there, and a failure midway would leave the only copy of the files in doubt. The target node therefore gets a new container in the state `moving`, which adds one fact, its source `moves_from`. The system disk goes as a saved image over the existing image transfer, a local data volume is copied as a whole into a new one, and a shared data volume goes over in the last transaction. GPUs are claimed only when the files are there, so a copy holds none. The old container can be neither started nor deleted while it is copied; its owner deletes it afterwards. After a restart, the server works out the step left to do from what the nodes have.

## Rejected approaches

- **An installable application.** See the background.
- **One SSH port per container.** The port pool is finite, firewalls must open ranges, and the platform could not cut connections when an account is disabled.
- **A gateway that terminates SSH.** It would see the session's content and would have to reimplement sftp, port forwarding and ptys.
- **Requiring sshd in the image.** Most existing images have none, and users would have to build an image before they can log in.
- **Turning SSH into the web terminal.** A command line works, but `scp`, VS Code and port forwarding do not, and the session's content would pass through the server.
- **A small program of its own for containers.** It would be smaller, but one more thing to build, embed and check for each architecture, while the node already has an agent of the right one.
- **Publishing ports on the node.** They are fixed when the container is created; adding one would mean a new container.
- **A shared bridge whose containers reach each other.** One person's service without a password would be open to everyone on the machine.

## Limits

Isolation is designed for one organization whose members trust each other but make mistakes. Ordinary containers share the kernel with the host, and no promise is made to stop a malicious user from escaping. To rent capacity to outsiders, use virtual machines as nodes.

## Extension level

L1 configuration under [ADR 0084](0084-extension-levels-and-table-kind-registry.md): which nodes are open, quotas and the reclaim policy are administrator settings; the rules are all in the core and not open to extensions.

<!-- translation-source-sha256: b1a149951e8b0a39d7b0bb731c41052b55729dc3b33980e482a9e5d287dc3384 # ADR 0173: Compute containers are a native platform feature; SSH goes through one gateway; container ports are dialed inside the network namespace -->

<!-- translation-source-sha256: 1ae482c0c2854f2b939b253de4484abf8b00fc32c97d441e05c15b59e41b343f ## Background -->

<!-- translation-source-sha256: cbadeb469e3bcbc1b4884ce0fa4a3d0ca33cf73db89b8da87a1b6844c332cb9b ## Decision -->

<!-- translation-source-sha256: fde72ae70205425460fd2ce3a19de35667a4086bb566d2b8b894fb5893173682 ## Rejected approaches -->

<!-- translation-source-sha256: 4e9f0ec82a19a4e5b6782e2ac6fdb03d7d3fc7f870442614988b2d25554abefb ## Limits -->

<!-- translation-source-sha256: cee6d2625b05d9627311ed43711dda9c694f5f7c3c175c723635fb7cd5dc99d5 ## Extension level -->
