# Images for compute containers

The images the console offers when a compute container is created. One `Dockerfile`, one stage each:

| Stage | What is in it | Web interface |
| --- | --- | --- |
| `ssh` | Ubuntu 24.04, sshd, git, tmux, vim, Python 3 with pip and venv | none |
| `code` | `ssh` plus [code-server](https://github.com/coder/code-server) (MIT), VS Code in the browser; extensions come from Open VSX | port 8080 |

What every one of them keeps to:

- The user is root, as the console's SSH command expects. sshd takes public keys only, from
  `/etc/gpuworks/access/authorized_keys`. The node keeps that file up to date, so a key added or removed in the console
  counts at once.
- The web interface asks for the password chosen when the container was created
  (`/etc/gpuworks/access/web_password_hash`). Without one it does not start, because its port may be open to
  everybody; ssh and the console's terminal work all the same.
- The container stays up when its web interface ends.
- The caches of pip, conda, Hugging Face and ModelScope are in `/workspace`, the data volume, so the system disk stays
  small and changing cards stays quick.
- No host keys and no passwords are in an image. No GPU driver either: the container runtime brings the node's.

## Build and check

```sh
cd build/compute-container-images
docker build --target ssh  --build-arg APT_MIRROR=mirrors.aliyun.com -t gpuworks-cc-dev:ssh .
docker build --target code --build-arg APT_MIRROR=mirrors.aliyun.com -t gpuworks-cc-dev:code .
./test.sh gpuworks-cc-dev:ssh gpuworks-cc-dev:code
```

`APT_MIRROR` is used while building only. `test.sh` starts containers in the local docker and checks the points above.
