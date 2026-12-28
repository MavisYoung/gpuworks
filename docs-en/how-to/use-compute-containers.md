# Use Compute Containers: Create, Connect, and Build an Image

This page shows how to create a compute container, connect to it over SSH, with VS Code or in a browser, and build an image that accepts SSH. For what a container, a data volume and an image each keep, see [Compute Containers](../explanation/compute-containers.md).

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
4. Add a port for each service in the container that you want to reach from a browser.
5. Choose **Create and start**. When not enough GPUs are free, wait in the queue or take one of the other models and counts offered.

To change the GPUs, CPU or memory later, stop the container and choose **Start with other hardware**.

## Connect over SSH

SSH needs an image with sshd. An image without it only has the web terminal; [build one](#让镜像支持-ssh) as shown below.

Copy the command under **Ways in** in the container's details and run it on your machine:

```bash
ssh -J gw@gpu.example.com:2222 root@cc-0123456789ab
```

A key added now also works for running containers, without a restart.

## Connect with VS Code

1. Install the **Remote - SSH** extension.
2. Copy the SSH configuration from the container's details to `~/.ssh/config` on your machine.
3. Run **Remote-SSH: Connect to Host** in VS Code and choose the container's ID.

`scp`, `sftp`, `rsync` and port forwarding use the same configuration, for example `scp model.bin cc-0123456789ab:/workspace/`.

## Open a Service in the Browser

The service has to listen on `0.0.0.0`; one that listens on `127.0.0.1` cannot be reached from outside. Jupyter, for example:

```bash
jupyter lab --ip 0.0.0.0 --port 8888 --allow-root
```

Add port `8888` in the container's details, then choose **Open**. Who can open it is one of:

- **Public**: everybody who knows the address. The platform does not ask for a login, so the service needs a password or token of its own.
- **Only me**: the owner and administrators, signed in to the console.

## Save and Reuse an Environment

After installing software choose **Save as image**: the system disk becomes an image. It does not include the data volume, and only the node that saved it holds it, so a container made from it runs there only.

The **Images** tab lists the images you saved. Create a container from one there, or delete those you no longer need. An image that a container was made from cannot be deleted.

## Move to Another Machine

A stopped container stays on its node. When that machine never has free GPUs, or you need another model, move the container:

1. Stop it and choose **Move to another node** in its details.
2. Choose the GPU model, the count and the node. When the platform chooses the node, it prefers one with free GPUs.
3. Choose **Start the move**. The platform makes a container on that node, copies the files and then starts it; without free GPUs it waits in the queue.

The old container and its files are kept. Delete the old container and data volume yourself once the new one works.

Until the copy is done, both machines have to be online, and the old container can be neither started nor deleted. A copy that fails loses no files: choose **Start** on the new container to try again, or delete it to give up the move.

After a move these are different:

- The container ID and the SSH command are new, so update `~/.ssh/config`.
- The addresses of the HTTP ports are new.
- There is one more saved image, which the new container was made from. It counts towards the limit on saved images.

## Let an Image Accept SSH

The platform keeps the public keys that may log in at `/etc/gpuworks/access/authorized_keys` in the container, and updates the file when keys are added or removed. The image has to install sshd, have it read this file, and run it at the start:

```dockerfile
FROM ubuntu:24.04
RUN apt-get update \
 && apt-get install -y --no-install-recommends openssh-server \
 && rm -rf /var/lib/apt/lists/* /etc/ssh/ssh_host_*
RUN printf '%s\n' \
  'AuthorizedKeysFile /etc/gpuworks/access/authorized_keys' \
  'PasswordAuthentication no' > /etc/ssh/sshd_config.d/gpuworks.conf
COPY start.sh /usr/local/bin/start.sh
CMD ["sh", "/usr/local/bin/start.sh"]
```

`start.sh`:

```bash
mkdir -p /run/sshd
ssh-keygen -A
printenv | grep -vE '^(HOME|PWD|OLDPWD|SHLVL|HOSTNAME|TERM|_)=' > /etc/environment
exec /usr/sbin/sshd -D -e
```

- The build removes the host keys and `ssh-keygen -A` makes them at the first start, so each container has its own and keeps them over restarts.
- The `printenv` line gives the container's environment to SSH sessions. Without it, a login does not see the variables set in the console.
- sshd has to listen on port 22. To log in as another user, create that user in the image and fill in **SSH user** when you create the container.
- To run Jupyter or another service as well, start it in the background with `&` before `exec`.

## When You Cannot Connect

| What you see | What to check |
|---|---|
| No SSH command in the container's details | An administrator has not opened the SSH entry yet |
| The entry times out | Run `nc -vz <entry host> 2222` on your machine; if it fails, check the firewall |
| The entry refuses the key | Whether the key was added to **your own** account, and `ssh -v` uses its private key |
| The entry accepts, the container refuses the connection | The image has no sshd or it does not run: look at **Logs**, or log in with the web terminal |
| The container refuses the key | Whether `AuthorizedKeysFile` of sshd names the file above |
| A page does not open | Whether the service listens on `0.0.0.0`, and on the port you added |

## Keep Docker off Your Network's Addresses

By default Docker gives new networks addresses from `172.17.0.0` to `172.31.255.255`. If your site uses these addresses too, a new Docker network can cut a node off. The platform chooses the network of compute containers itself, so they are not affected; other Docker networks on the node, such as those `docker compose` creates, still carry this risk.

Run **Diagnose** in the node's details. When it finds an overlap it gives a setting to copy, such as:

```json
{"default-address-pools": [{"base": "100.64.0.0/18", "size": 24}]}
```

Merge it into `/etc/docker/daemon.json` on the node and restart Docker. The restart stops containers unless `live-restore` is on. Existing networks move to the new addresses only when they are created again. The platform does not change Docker's settings.

<!-- translation-source-sha256: 5b3f3b63747090e7840a52d6f58a0b7f4b23c4b9eaa32bee37b2b8f67c07861d # Use Compute Containers: Create, Connect, and Build an Image -->

<!-- translation-source-sha256: b00fbc290e97216c6883d4204a8dd22a08695644ecb601c94d1a74faa9b779b0 ## Open Nodes and Entries (Administrators) -->

<!-- translation-source-sha256: c5afd8903e92b98d28c7d99b56dc6ec7072865178b8db87328a3f4bc35cb1de3 ## Create a Container -->

<!-- translation-source-sha256: f45af06713640aa068f3286a53ddfdcca551b89b1917dbec7b293d76e57b4aa4 ## Connect over SSH -->

<!-- translation-source-sha256: 292fea03074e37e9bce69824345c1ec1be552d930a2ee5eef6c936bbcbfb1675 ## Connect with VS Code -->

<!-- translation-source-sha256: ec1d8fd75352753013e38de058a6de25640ba4152cc7291f5cd8833d2932bfda ## Open a Service in the Browser -->

<!-- translation-source-sha256: cf5c9b9f5a80f75205e2e1168f2b205d602c168d55a7cd7188b43813b4306624 ## Save and Reuse an Environment -->

<!-- translation-source-sha256: 9b58dd8fab7ca7a49ec37539446a8a5e5ff4a29d30a04fe7f2371a365047a114 ## Move to Another Machine -->

<!-- translation-source-sha256: 4af381a0b4e736b4ce06d2ec86cbd0f1e127ac068e4a57b4a5555c78f641b3d3 ## Let an Image Accept SSH -->

<!-- translation-source-sha256: 7c29eabecd3f20d5eb7a04a1f6bd6e17be40debd4a624a584e5f1fd37efdb7e0 ## When You Cannot Connect -->

<!-- translation-source-sha256: ed53b5741d0ece0d72928c837aeb8aa711204fc0c337036ba61b8b0b386763f3 ## Keep Docker off Your Network's Addresses -->
