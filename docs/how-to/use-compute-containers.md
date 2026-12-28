# 使用算力容器：新建、连接与自制镜像

本文说明怎样新建一个算力容器，用 SSH、VS Code 或浏览器连接它，以及怎样做一个能用 SSH 登录的镜像。容器、数据卷和镜像各自保存什么，见[算力容器](../explanation/compute-containers.md)。

## 开放节点与连接入口（管理员）

节点默认不开放。打开**设置 → 算力容器**：

1. 在**开放范围与配额**里选开放的节点，并设置每人最多用几张卡、几个容器。
2. 首次开放节点时，按提示打开**连接入口**。没有入口时，用户只能用控制台里的网页终端。
   - **SSH 入口**：所有容器共用一个端口，默认 `2222`。
   - **HTTP 端口入口**：容器里的网页服务各占一个端口，默认范围 `20000-20099`。有泛域名解析时可以改用域名。
3. 在防火墙上放行这些端口。

入口的全部写法见[配置参考](../reference/configuration.md#算力容器的-ssh-网关)。

## 新建容器

1. 在**算力容器 → SSH 密钥**里添加你的公钥，即本机 `~/.ssh/id_ed25519.pub` 里的那一行。没有就先运行 `ssh-keygen -t ed25519`。
2. 在**容器**页点**新建容器**，填写名称、镜像、GPU 型号和张数。张数填 0 就只使用 CPU。
3. 选择数据卷。它挂载在 `/workspace`，删除容器后仍保留，需要长期保存的文件放在这里。
4. 需要从浏览器访问容器里的服务时，添加对应的端口。
5. 点**创建并启动**。没有足够的空闲 GPU 时，可以排队，或按提示换成别的型号和张数。

之后要换卡数、CPU 或内存，先停止容器，再点**修改配置后启动**。

## 用 SSH 连接

SSH 需要镜像里有 sshd。没有的镜像只能用网页终端，或按[下文](#让镜像支持-ssh)制作一个。

在容器详情的**访问方式**里复制命令，在自己的电脑上运行：

```bash
ssh -J gw@gpu.example.com:2222 root@cc-0123456789ab
```

新添加的公钥对运行中的容器也有效，不用重启。

## 用 VS Code 连接

1. 安装 **Remote - SSH** 扩展。
2. 把容器详情里的 SSH 配置复制到自己电脑的 `~/.ssh/config`。
3. 在 VS Code 里运行 **Remote-SSH: Connect to Host**，选择这个容器的编号。

`scp`、`sftp`、`rsync` 和端口转发也使用同一份配置，例如 `scp model.bin cc-0123456789ab:/workspace/`。

## 从浏览器打开容器里的服务

服务要监听 `0.0.0.0`，只监听 `127.0.0.1` 时从外面打不开。例如 Jupyter：

```bash
jupyter lab --ip 0.0.0.0 --port 8888 --allow-root
```

在容器详情里添加端口 `8888`，再点**打开**。访问范围有两种：

- **公开**：知道地址的人都能打开，平台不检查登录。服务自己要有密码或令牌。
- **仅自己**：只有登录了控制台的主人和管理员能打开。

## 保存与复用环境

装好软件后点**保存为镜像**，系统盘会保存成一个镜像。它不包含数据卷，只存在于保存它的节点上。

在**镜像**页可以查看自己保存的镜像、用它新建容器，或删除不再需要的。有容器由它创建时不能删除。

## 让镜像支持 SSH

平台把允许登录的公钥放在容器里的 `/etc/gpuworks/access/authorized_keys`，增删公钥时自动更新。镜像需要安装 sshd，让它读取这个文件，并在启动时运行：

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

`start.sh`：

```bash
mkdir -p /run/sshd
ssh-keygen -A
printenv | grep -vE '^(HOME|PWD|OLDPWD|SHLVL|HOSTNAME|TERM|_)=' > /etc/environment
exec /usr/sbin/sshd -D -e
```

- 构建时删除主机密钥，由 `ssh-keygen -A` 在首次启动时生成，这样每个容器的主机密钥各不相同，重启后不变。
- `printenv` 那一行把容器的环境变量交给 SSH 会话。没有它，登录后看不到控制台里设置的变量。
- sshd 要监听 22 端口。用别的用户登录时，在镜像里创建该用户，并在新建容器时填写**SSH 用户名**。
- 要同时运行 Jupyter 等服务，在 `exec` 之前用 `&` 放到后台。

## 连不上时

| 现象 | 检查 |
|---|---|
| 容器详情里没有 SSH 命令 | 管理员还没有打开 SSH 入口 |
| 连接入口超时 | 在自己的电脑上运行 `nc -vz <入口主机> 2222`，不通时检查防火墙 |
| 入口拒绝公钥 | 公钥是否已添加到**你自己的**账号，`ssh -v` 里用的是不是对应的私钥 |
| 入口通过后，容器拒绝连接 | 镜像里没有 sshd，或它没有运行：在**日志**里查看，或用网页终端登录检查 |
| 容器拒绝公钥 | sshd 的 `AuthorizedKeysFile` 是否指向上面的文件 |
| 网页打不开 | 服务是否监听 `0.0.0.0`，端口号与添加的是否一致 |

## 避免 Docker 占用内网地址

Docker 默认从 `172.17.0.0` 到 `172.31.255.255` 给新网络分配地址。机房内网也用这些地址时，新建一个 Docker 网络就可能让节点断网。算力容器的网络由平台指定网段，不受影响；同一节点上的其他 Docker 网络（例如 `docker compose` 创建的）仍有这个风险。

在节点详情里运行**诊断**，发现重叠时会给出可以复制的设置，形如：

```json
{"default-address-pools": [{"base": "100.64.0.0/18", "size": 24}]}
```

把它合并到节点的 `/etc/docker/daemon.json`，再重启 Docker。重启会停止容器，开启了 `live-restore` 的除外。已有的网络要重建才会换到新网段。平台不修改 Docker 的设置。
