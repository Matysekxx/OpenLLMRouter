[English](../../en/install/01-install.md) · **简体中文**

# 安装与部署

[快速开始](../../../README.md#quick-start) · [动态模型目录](../architecture/05-catalog-sync.md)

## Docker Compose

在 3001 端口上同时跑起 API 和仪表盘，并把 SQLite 持久化到一个具名卷里。

**前置条件：** Docker、Docker Compose、OpenSSL。

*在 macOS / Linux 上（Bash）：*
```bash
git clone https://github.com/Matysekxx/OpenLLMRouter.git
cd OpenLLMRouter

# 生成用于静态存储密钥的加密密钥
ENCRYPTION_KEY="$(openssl rand -hex 32)"
printf "ENCRYPTION_KEY=%s\nPORT=3001\n" "$ENCRYPTION_KEY" > .env

docker compose up -d
```

*在 Windows 上（PowerShell）：*
```powershell
git clone https://github.com/Matysekxx/OpenLLMRouter.git
cd OpenLLMRouter

$Bytes = New-Object Byte[] 32
[Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($Bytes)
$ENCRYPTION_KEY = -join ($Bytes | ForEach-Object { "{0:x2}" -f $_ })
"ENCRYPTION_KEY=$ENCRYPTION_KEY`nPORT=3001" | Out-File -Encoding utf8 .env
docker compose up -d
```

> **在 Docker 下创建第一个账户。** 使用这个 Compose 文件时，端口只发布在 `127.0.0.1` 上，所以本机的浏览器无需代码即可创建第一个账户。使用 `HOST_BIND=0.0.0.0`、直接 `docker run`，或前面有反向代理时，需要启动代码：在还没有任何仪表盘账户时，服务器每次启动都会在日志（`docker compose logs openllmrouter`）里打印一个一次性代码：`First-run setup code: <代码>`。第一次提交后，注册表单会显示 **启动代码** 字段，在其中输入代码。早前安装的 `docker-compose.yml` 在更新之前仍会要求代码。[声明式启动配置](#声明式启动配置)中的 `admin` 条目可以直接创建账户，此时不会生成代码。

> **想从另一台机器访问？** 默认情况下容器只发布在 `127.0.0.1` 上，所以从别的设备打开 `http://<服务器 IP>:3001` 是加载不出来的（页面会一直卡住）。想把它暴露到局域网，比如让树莓派在 `http://192.168.1.x:3001` 上可访问，就用 `HOST_BIND=0.0.0.0` 启动：
>
> ```bash
> HOST_BIND=0.0.0.0 docker compose up -d
> ```
>
> 只在你信任的网络里这么做：这个代理是单用户的，唯一的防护就是那把统一 API 密钥。

> **宿主机连得上提供方，容器里却连不上？** 容器有自己独立的网络栈，所以有两件在你机器上成立的事，到了容器里并不成立：
>
> - **`127.0.0.1` 在容器里指的是容器自己，不是你的机器。** 如果你是通过宿主机上的代理客户端（Clash、v2rayN、sing-box，或公司代理）访问提供方，请把 OpenLLMRouter 指向宿主机：`PROXY_URL=socks5h://host.docker.internal:7890`。仓库自带的 `docker-compose.yml` 已经把 `host.docker.internal` 映射到宿主网关，所以在 Linux 上的原生 Docker 里同样可用，不只是 Docker Desktop。另外代理本身也要允许来自 loopback 以外的连接（Clash 里是 `allow-lan: true`）。
> - **纯 IPv6 的宿主机需要在 Docker 里开启 IPv6。** 默认的 bridge 网络只有 IPv4，所以在没有 IPv4 出口的宿主机上，容器什么都连不上，连 DNS 也一样。在 `/etc/docker/daemon.json` 里加上 `"ipv6": true`、`"ip6tables": true` 和一个 `"fixed-cidr-v6"` 网段，然后重启 Docker。
>
> 想知道自己属于哪一种，直接问容器：
>
> ```bash
> docker compose exec openllmrouter node -e "fetch('https://generativelanguage.googleapis.com/').then(r=>console.log('ok',r.status)).catch(e=>console.log('fail',e.cause?.code||e.message))"
> ```

## 本地开发

**前置条件：** Node.js 20.18 或更高（`package.json` `engines` 中的 `>=20.18.0`），npm 10+。如果 `better-sqlite3` 无法安装或加载（例如在没有预编译二进制、也没有 C++ 构建工具链的 Node.js 版本上），服务器会记录原因，并在 Node.js 22.13 或更高版本上改用内置的 `node:sqlite` 驱动。

*在 macOS / Linux 上（Bash）：*
```bash
git clone https://github.com/Matysekxx/OpenLLMRouter.git
cd OpenLLMRouter
npm install
ENCRYPTION_KEY="$(node -e 'console.log(require("crypto").randomBytes(32).toString("hex"))')"
printf "ENCRYPTION_KEY=%s\nPORT=3001\n" "$ENCRYPTION_KEY" > .env
npm run dev
```

*在 Windows 上（PowerShell）：*
```powershell
git clone https://github.com/Matysekxx/OpenLLMRouter.git
cd OpenLLMRouter
npm install
$ENCRYPTION_KEY = node -e "console.log(require('crypto').randomBytes(32).toString('hex'))"
"ENCRYPTION_KEY=$ENCRYPTION_KEY`nPORT=3001" | Out-File -Encoding utf8 .env
npm run dev
```

启动必须要有 `ENCRYPTION_KEY`。当 `NODE_ENV` 不是 `production` 且没有设置它时，服务会自动生成一个开发用的密钥，并保存到 SQLite 数据库旁边的 `.encryption-key` 文件（权限 0600）里，而不是存进数据库。以前把密钥存在数据库里的旧安装，会在首次启动时迁移到这个文件。不要在放着真实提供方密钥的环境里依赖这个兜底行为，请显式设置 `ENCRYPTION_KEY`。

### 轮换加密密钥

存储的密文用的是 AES-256-GCM，所以直接改 `ENCRYPTION_KEY` 不会重新加密任何东西——它只会让所有提供方密钥、按密钥的代理覆盖、客户端配置档凭据以及已保存的 Fetch Relay 令牌同时解不开。请先停掉服务，把它们重新加密：

```bash
# 1. 生成新密钥
NEW_KEY="$(node -e 'console.log(require("crypto").randomBytes(32).toString("hex"))')"

# 2. 预演（只读，不写入任何内容）
cd server
ENCRYPTION_KEY=<旧密钥> npm run rotate-encryption-key -- \
  --new-key "$NEW_KEY" --dry-run

# 3. 正式轮换
ENCRYPTION_KEY=<旧密钥> npm run rotate-encryption-key -- --new-key "$NEW_KEY"
```

`--old-key <hex>` 可以覆盖从 `ENCRYPTION_KEY` 读到的密钥，`--db <path>` 用来指向 `server/data` 以外的数据库。只有当每一个值都能解密时才会写入，所以旧密钥填错会以非零状态退出，数据库保持原样。

之后把新密钥写进 `.env`（`ENCRYPTION_KEY=$NEW_KEY`）并重启。Docker 镜像里没有 `tsx`，也没有 TypeScript 源码，所以 `npm run rotate-encryption-key` 在那里不能用。请先停止容器（`docker compose stop openllmrouter`），再在一次性容器中运行编译后的脚本，它从 `.env` 读取旧密钥并使用挂载的数据库：`docker compose run --rm openllmrouter node server/dist/scripts/rotate-encryption-key.js --new-key "$NEW_KEY"`。然后用更新后的 `.env` 重启容器。轮换前请先备份数据库文件。

请求分析数据默认保留 90 天或 100000 条请求记录，以先触发的那个上限为准。在 `.env` 里设置 `REQUEST_ANALYTICS_RETENTION_DAYS=0` 或 `REQUEST_ANALYTICS_MAX_ROWS=0` 可以分别关掉对应的保留上限。提供方额度历史（`provider_quota_observations`）默认保留 7 天或 50000 行；可用 `QUOTA_OBSERVATIONS_RETENTION_DAYS` 和 `QUOTA_OBSERVATIONS_MAX_ROWS` 调整。清理会释放数据库文件内部的页，但不会缩小文件本身；要回收磁盘空间，请在应用停止时运行 `VACUUM`。

打开 http://localhost:5173 （Vite 开发界面），在 **密钥** 页添加你的提供方密钥，按喜好调整 **回退链** 的顺序，然后在 **密钥** 页顶部拿到你的统一 API 密钥。这个统一密钥就是你的 OpenAI SDK 要指向的东西。

> **想从局域网里的另一台设备访问开发界面？** 用 `npm run dev:lan`。它会把 `--host` 透传给 Vite，Vite 随后会打印一个 `Network: http://<你的 IP>:5173` 的地址，你可以在手机或另一台机器上打开。（直接写 `npm run dev -- --host` 在这里*不*管用：根目录的 `dev` 脚本是一个 `concurrently` 包装器，这个参数根本传不到 Vite。）API 调用走 Vite 的开发代理，所以不需要额外的服务端配置。

不用 Docker 的生产构建：

```bash
npm run build
node server/dist/index.js     # 服务和仪表盘都在 :3001 上提供
```

## 声明式启动配置

为了让 Docker 或服务器安装可以重复复现，OpenLLMRouter 支持在每次启动时应用一份 JSON 配置。设置 `FREEAPI_CONFIG_PATH=/path/to/config.json`，或者把同样的 JSON 放进 `FREEAPI_CONFIG_JSON`。这份配置是幂等的：已存在的密钥、自定义提供方、模型改动、回退链条目和路由设置会被更新，而不是重复添加。

```json
{
  "admin": { "email": "ops@example.com", "password": "change-me-min-8-chars" },
  "keys": [
    { "platform": "groq", "key": "gsk_...", "label": "main" },
    { "platform": "google", "key": "AIza...", "enabled": true }
  ],
  "customProviders": [
    {
      "baseUrl": "http://host.docker.internal:11434/v1",
      "label": "Ollama",
      "models": [
        { "model": "llama3.1:8b", "displayName": "Local Llama", "supportsTools": true }
      ]
    }
  ],
  "models": [
    {
      "platform": "groq",
      "modelId": "llama-3.3-70b-versatile",
      "displayName": "Llama 3.3 70B",
      "supportsTools": true,
      "fallbackEnabled": true
    }
  ],
  "routing": { "strategy": "balanced" }
}
```

没有 `apiKey` 的自定义提供方（例如上面的 Ollama 条目）会被存为免密钥端点，与在 **密钥** 页把密钥留空的效果相同。之后在配置里加上 `apiKey`，会原地替换这个占位值。如果该端点已经有密钥（例如在仪表盘里添加的），不带 `apiKey` 的配置条目会保留它。

有两个可选的顶层字段用于首次运行时的初始化：

- **`admin`** 创建第一个仪表盘账户，但仅限于尚无任何账户时——已被认领的安装会忽略该条目并给出警告，因此这份配置永远无法接管它。由于配置在 HTTP 监听器启动之前应用，`admin` 条目还会彻底关闭未鉴权的首次运行设置窗口：不会生成启动代码，`POST /api/auth/setup` 从第一个请求起就返回 409。
这份配置里含有明文机密（提供方密钥、管理员密码、许可证密钥），所以要像对待 `ENCRYPTION_KEY` 一样保护这个文件或环境变量的值。

如果两个自定义端点提供同一个模型 id，请在 `models` 或 `fallback` 条目里加上 `"endpoint"` 来指明你说的是哪一个，填端点的 URL，或者仪表盘显示在它旁边的那个短标识。不加的话，一条能匹配到多个端点的条目会被跳过，而不是随便挑一个应用：

```json
{
  "models": [
    { "platform": "custom", "modelId": "deepseek-v3.1", "endpoint": "https://relay-b.example.com/v1", "enabled": false }
  ]
}
```

如果配置文件不是合法的 JSON，或者不符合格式（未知字段、类型错误、`custom` 密钥缺少 `baseUrl`），服务器会在启动时报出原因并停止，配置中的任何内容都不会被应用。如果某个条目格式正确，但无法应用到服务器当前的状态，它会被跳过，配置的其余部分照常应用：本版本不认识的平台、现在匹配到多个端点或没有匹配到端点的 `models` 或 `fallback` 条目，或者需要密钥却没有提供密钥的密钥条目。每个被跳过的条目都会在服务器日志里写一条 `[config]` 警告，所以修改配置后请查看日志。

## 更新

运行 `docker compose up --build -d`，保留数据卷和加密密钥。

## 凭据与数据存放位置

桌面应用 **不需要设置用户名或密码**。服务器版会用邮箱加密码的账号把仪表盘挡在登录后面，而桌面版不同：它用一个隐藏的本地账号自动登录仪表盘，所以你永远不会被要求输入凭据，也不需要有一个。

你唯一需要的凭据是那把 **统一 API 密钥**，也就是你的 OpenAI/Anthropic 客户端要指向的 `openllmrouter-…` 令牌。可以从这两个地方拿到：

- 托盘悬浮窗：点击托盘图标，然后点 **复制密钥**；或者
- 仪表盘 **密钥** 页的顶部（托盘 → **打开仪表盘**）。

你不需要手动打开或编辑 `freeapi.db`。

你的设置和数据按操作系统存放在一个文件夹里（迁移到另一台机器或搬进容器时，复制它就行）：

| 操作系统 | 位置 |
|----|----------|
| Windows | `%APPDATA%\OpenLLMRouter\`（例如 `C:\Users\<你>\AppData\Roaming\OpenLLMRouter\`） |
| macOS | `~/Library/Application Support/OpenLLMRouter/` |
| Linux | `~/.config/OpenLLMRouter/` |

这个文件夹里有 `freeapi.db`（全部密钥、模型和设置，加密存储）、`config.json`（窗口、主题、端口、局域网偏好）和 `logs/freeapi.log`（如果应用有终端，本该打印到终端里的内容）。搬迁安装时复制前两个即可。对于服务器（非桌面）部署，对应的状态是 `.env` 文件和位于 `server/data/freeapi.db`（或者 `FREEAPI_DB_PATH` 指向的位置）的 SQLite 数据库。

## 常见问题：密码、日志、卸载

### 我忘了仪表盘密码

**桌面应用：没有密码。** 仪表盘用一个隐藏的本地账号自动登录，所以没有需要记住的东西，也没有需要重置的东西。如果看不到仪表盘，就从托盘图标 → **打开仪表盘** 打开它。同一台电脑上的浏览器标签页（例如 http://127.0.0.1:31415 ）也以同样的方式登录。只有通过局域网访问的其他设备才会被要求登录。

**服务器安装**（Docker、一行命令、`npm run dev`）确实有邮箱加密码的账号，而且没有邮件投递服务可以发送重置链接。流程是一个打印到服务器日志里的一次性验证码：

1. 在登录页点击 **忘记密码？**，然后点击 **发送重置码**。
2. 从服务器日志（见下文）里读出验证码。它看起来是这样的：

   ```
     Password-reset code: HWNHPU5QGZ
     Enter this code on the reset form to set a new password.
   ```

3. 把它和你的新密码一起填进重置表单。

验证码 **15 分钟** 内有效，申请新的验证码会使之前的失效。请求有限流，所以申请一次之后耐心等待，不要反复点击。

### 日志在哪里？

| 安装方式 | 日志去向 |
|----------------|--------------------|
| Docker Compose | `docker compose logs -f openllmrouter` |
| 纯 Docker | `docker logs -f <container>`（用 `docker ps` 查看名称） |
| 一行命令安装 | `cd ~/openllmrouter && docker compose logs -f openllmrouter` |
| `npm run dev` / `node server/dist/index.js` | 运行服务器的那个终端 |
| 桌面应用 | `<数据目录>/logs/freeapi.log`——托盘图标 → 右键 → **打开日志文件夹** |

桌面应用没有附带终端，所以它还会把打印的所有内容同时写进一个文件：[上文](#凭据与数据存放位置)列出的数据目录下 `logs` 文件夹里的 `freeapi.log`，例如 macOS 上的 `~/Library/Application Support/OpenLLMRouter/logs/freeapi.log`。它保留当前文件加一个轮转出来的 `freeapi.log.1`，每个 1 MB。用任意文本编辑器打开即可；上面的重置验证码也会出现在里面。

### 如何卸载？

移除应用永远不会删除你的数据目录——删除它是另一个需要刻意执行的步骤，这也是可以放心覆盖重装的原因。

**桌面应用**

1. 从托盘菜单退出（**退出 OpenLLMRouter**）。如果你在悬浮窗里打开过 *登录时启动*，请先把它关掉，以免留下失效的登录项。
2. 移除应用：
   - **macOS**——把 `OpenLLMRouter.app` 从 `/Applications` 拖到废纸篓。
   - **Windows**——*设置 → 应用 → 已安装的应用 → OpenLLMRouter → 卸载*。
   - **Linux**——删除 AppImage；`.deb` 用 `sudo apt remove openllmrouter`，`.rpm` 用 `sudo dnf remove openllmrouter`。
3. 删除数据目录，彻底移除你的密钥、设置和日志：
   - **Windows**——`%APPDATA%\OpenLLMRouter\`
   - **macOS**——`~/Library/Application Support/OpenLLMRouter/`
   - **Linux**——`~/.config/OpenLLMRouter/`

**Docker**

```bash
docker compose down -v            # -v 会一并删除 openllmrouter-data 卷
docker image rm openllmrouter:latest
rm -rf ~/openllmrouter               # 一行命令安装的目录：.env + compose 文件
```

如果想保留数据库以便日后重装，就去掉 `-v`。

**从源码安装**——删除检出的目录即可。要紧的状态是 `.env` 和 `server/data/freeapi.db`（或者 `FREEAPI_DB_PATH` 指向的位置），如果打算以后回来，请先备份这两个。
