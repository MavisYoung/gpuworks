# Use Compute Containers: Create and Connect

This page shows how to create a compute container and connect to it over SSH, with VS Code or in a browser. For what a container, a data volume and an image each keep, see [Compute Containers](../explanation/compute-containers.md).

## Open Nodes and Entries (Administrators)

No node is open by default. Go to **Settings → Compute containers**:

1. Under **Open nodes and quotas**, choose the open nodes and set how many GPUs and containers one person may have.
2. When you open the first nodes, open the **Connection entries** as offered. Without an entry, users only have the web terminal of the console.
   - **SSH entry**: one port for all containers, `2222` by default.
   - **HTTP port entry**: each web service in a container takes one port, `20000-20099` by default. With a wildcard DNS record, host names can be used instead.
3. Allow these ports in the firewall.

See the [configuration reference](../reference/configuration.md#算力容器的-ssh-网关) for every way to write the entries.

## Create a Container

1. Under **Compute containers → SSH keys**, add your public key: the line in `~/.ssh/id_ed25519.pub` on your machine. If there is none, run `ssh-keygen -t ed25519` first.
2. On the **Containers** tab choose **New container** and fill in the name, image, GPU model and count. A count of 0 uses the CPU only.
3. Choose a data volume. It is mounted at `/workspace` and stays when the container is deleted, so keep files you need for long there.
4. Choose the keys that can sign in to this container over SSH. A single key is chosen already. Without a key you can still create the container and use the web terminal.
5. Choose what to **Run at start**. SSH and the web terminal work whichever you choose:
   - **Run nothing**: log in and start what you need. Choose this for development.
   - **Run a command**: **Start command** first shows the image's own (`ENTRYPOINT` and `CMD`), for example the Jupyter it comes with. Leave or clear it to run the image as it is. Once changed, `/bin/sh` runs it, and it can have several lines.
6. Add a port for each service in the container that you want to reach from a browser.
7. Choose **Create and start**. When not enough GPUs are free, wait in the queue or take one of the other models and counts offered.

When the program ends, the container and SSH stay available, and the details show the exit code.

To change the GPUs, CPU or memory later, stop the container and choose **Start with other hardware**.

## Connect over SSH

The platform runs its own SSH server in every container. The image does not need sshd.

Copy the command under **Ways in** in the container's details and run it on your machine:

```bash
ssh -J gw@gpu.example.com:2222 root@cc-0123456789ab
```

A login sees the variables set in the console.

Only keys added to this container can sign in. To add or change them, choose **Change my keys** under **Ways in**; it takes effect at once, without a restart. A key newly added to your account does not enter existing containers.

An administrator who wants to sign in to somebody else's container over SSH adds their own key with the same button. The owner sees there whose keys the container has.

The login is `root` by default. For another user, the image has to have that user, and you fill in **SSH user** when you create the container. When the image itself runs as a user other than root, every login is that user.

## Connect with VS Code

1. Install the **Remote - SSH** extension.
2. Copy the SSH configuration from the container's details to `~/.ssh/config` on your machine.
3. Run **Remote-SSH: Connect to Host** in VS Code and choose the container's ID.

`scp`, `sftp`, `rsync` and port forwarding use the same configuration, for example `scp model.bin cc-0123456789ab:/workspace/`. `rsync` has to be installed in the image as well. When an older `scp` reports that the command is not found, add `-s`.

## Open a Service in the Browser

The service has to listen on `0.0.0.0`; one that listens on `127.0.0.1` cannot be reached from outside. Jupyter, for example:

```bash
jupyter lab --ip 0.0.0.0 --port 8888 --allow-root
```

Add port `8888` in the container's details, then choose **Open**. Who can open it is one of:

- **Public**: everybody who knows the address. The platform does not ask for a login, so the service needs a password or token of its own.
- **Only me**: the owner and administrators, signed in to the console.

## Save and Reuse an Environment

After installing software choose **Save as image**: the system disk becomes an image. It does not include the data volume, and only the node that saved it holds it.

The **Images** tab lists the images you saved. Create a container from one there, or delete those you no longer need. An image that a container was made from cannot be deleted.

## When You Cannot Connect

| What you see | What to check |
|---|---|
| No SSH command in the container's details | An administrator has not opened the SSH entry yet |
| The entry times out | Run `nc -vz <entry host> 2222` on your machine; if it fails, check the firewall |
| The entry refuses the key | Whether the key was added to **your own** account, and `ssh -v` uses its private key |
| `this key was not added to the container` | The key is in your account but not on this container: choose **Change my keys** under **Ways in** |
| The entry accepts, the container does not answer | Whether the container is **Running**; look for errors of the SSH server in **Logs** |
| The container refuses the login | Whether the user in the command exists in the image |
| The program's exit code is 137 | It was killed, most likely for going over the container's memory limit; stop the container and start it with more memory |
| A page does not open | Whether the service listens on `0.0.0.0`, and on the port you added |

## Keep Docker off Your Network's Addresses

By default Docker gives new networks addresses from `172.17.0.0` to `172.31.255.255`. If your site uses these addresses too, a new Docker network can cut a node off. The platform chooses the network of compute containers itself, so they are not affected; other Docker networks on the node, such as those `docker compose` creates, still carry this risk.

Run **Diagnose** in the node's details. When it finds an overlap it gives a setting to copy, such as:

```json
{"default-address-pools": [{"base": "100.64.0.0/18", "size": 24}]}
```

Merge it into `/etc/docker/daemon.json` on the node and restart Docker. The restart stops containers unless `live-restore` is on. Existing networks move to the new addresses only when they are created again. The platform does not change Docker's settings.

<!-- translation-source-sha256: 2477092d61076e9f93803ed606d99615169d399519efcadcd18843793e505aff # Use Compute Containers: Create and Connect -->

<!-- translation-source-sha256: b00fbc290e97216c6883d4204a8dd22a08695644ecb601c94d1a74faa9b779b0 ## Open Nodes and Entries (Administrators) -->

<!-- translation-source-sha256: 317e4a058c0df7448f03cb629284a74b83986e657bc7f16b0d2a07851c145b03 ## Create a Container -->

<!-- translation-source-sha256: 8512c1a3ae3341dd53f6bb39236213c9f9e74f32121f8740878fa79867eb4d45 ## Connect over SSH -->

<!-- translation-source-sha256: f694a7098534c9cfc993abed08c5a7553f9a1b881d8b4db4a3c76ce560fe80d3 ## Connect with VS Code -->

<!-- translation-source-sha256: ec1d8fd75352753013e38de058a6de25640ba4152cc7291f5cd8833d2932bfda ## Open a Service in the Browser -->

<!-- translation-source-sha256: a79b547d1d5c62c454e9561b851488927c8e75e691805f1739147978a2ae9556 ## Save and Reuse an Environment -->

<!-- translation-source-sha256: 6237b145caf48baaf61cc05d72e0ce8a4bbe5dc1ee39db893ce1805e8d24a76e ## When You Cannot Connect -->

<!-- translation-source-sha256: ed53b5741d0ece0d72928c837aeb8aa711204fc0c337036ba61b8b0b386763f3 ## Keep Docker off Your Network's Addresses -->
