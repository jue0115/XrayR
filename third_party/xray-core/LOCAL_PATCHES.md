# 本地 Xray-core 补丁

基线：上游 [v26.11.9](https://github.com/XTLS/Xray-core/releases/tag/v26.11.9)，
提交 `676eaf66f8f05d4d558ee7a74b4736623d3feeb9`。
XrayR 的 `go.mod` 使用本地版本标识 `v1.261109.0`，并继续通过 `replace`
引用本目录；源码固定来自上述官方标签，不使用 main 分支或未合入的 PR。
项目最低 Go 版本固定为 `1.27.4`，GitHub Actions 使用 `stable`（最新稳定版 Go），
Docker 构建镜像使用 `golang:1.27.4-alpine`；本机验证也使用 Go 1.27.4。

## 使用上游实现

- 纳入 v26.10.10 的全部上游增量：Lua DNS/路由脚本、TLS 内置根证书
  与 `useSystemCA`、SOCKS UDP Associate 入站计数、Mux 并发和 UDP 地址修复、
  DNS pubsub 容量修复、gRPC 重连、XDNS、MASQUE/WARP、WireGuard 和 TUN 更新。
  XrayR 自定义分流器同步上游的路由错误日志，保留本地统计和限速包装。
- GeoData：使用上游 `common/geodata` 的延迟加载、紧凑匹配器和缓存；
  删除旧版 `app/router/geosite_compact.go` 及其解析/匹配适配补丁。
- XHTTP：保留上游 `GetNormalized...` 返回指针、`atomic.Bool` 关闭状态和
  `WaitReadCloser` 原子读写实现，不恢复旧版实现。
- Hysteria：使用上游基于目标地址和 `MemoryStreamConfig` 的结构体缓存键，
  保留新版 QUIC、ChromeParrot、FinalMask 及拥塞控制逻辑。
- 不恢复上游已经删除的配置和不安全功能，包括 `allowInsecure` JSON 参数、
  Shadowsocks `none/plain`。

## 继续保留的补丁

- `infra/conf/xray.go`：继续支持旧版 freedom `settings.domainStrategy`，
  静默映射到新版 `streamSettings.sockopt.domainStrategy`，不输出该字段的弃用警告；
  XrayR 自动生成的出站及自定义出站配置均无需迁移。保留新版拨号实现、
  新格式支持及其他配置校验/警告，不回退整个出站模块。
- `common/net/destination.go`：`RawNetAddr` 对空地址返回 nil，避免 UDP 空指针崩溃。
- `app/proxyman`、`core/xray.go`：关闭入站活动连接并取消其连接上下文（`worker.go`），
  关闭 UDP 清理任务和出站池；动态处理器添加失败时回滚（同步上游 `inbound.go` 警告日志），
  关闭/移除处理器时释放其资源；`outbound/handler.go` 同步上游 Mux 默认并发配置。
- `proxy/freedom/freedom.go`：`blackhole` 等待期间监听 `ctx.Done()`，内核关闭时立即中断退出。
- `app/dns`：关闭缓存、DNS 客户端、周期清理任务及 DoH/DoQ 连接。
  新版 DNS Lua 状态池关闭与这些清理合并执行，不覆盖为上游仅关闭脚本的实现。
- `common/buf`、`common/mux`、`common/signal/pubsub`：复用挂起的超时读取，
  优先使用原生超时；超时包装器透传中断/关闭，避免黑洞超时后读取仍挂起；
  释放 Mux 清理任务和订阅状态。
- `transport/internet`：登记可重复调用的全局传输清理器，保护 DNS/出站管理器引用；
  关闭 gRPC、XHTTP、Hysteria 缓存。
- XHTTP：关闭 XMUX 客户端及 HTTP transport；使用可显式关闭的 HTTP/1 上传连接池。
  XMUX 配置使用指针，避免复制含锁的 protobuf 对象。
- Hysteria：未指定 QUIC keepalive 时保留 10 秒默认值；定期清理失效/空闲客户端，
  关闭 QUIC transport、UDP socket 和对应 TLS 证书监视器。
  周期任务在释放缓存锁后启动，避免首次同步清理触发死锁。
  纳入上游的实例状态关联与 `forced` 关闭标志；关闭/移除的客户端不可重新拨号。
  清理先复制缓存快照，释放缓存锁后检查实例状态和关闭客户端；删除前校验
  缓存仍指向同一个客户端，避免阻塞其他节点或删除并发创建的新客户端。
  保留可停止的 `task.Periodic` 与全局清理器，不恢复上游无法停止的 ticker。
- TLS/REALITY/ECH/OCSP：停止证书监视器；同步证书更新；复用并关闭 keylog 文件；
  限制 OCSP 请求时间、响应大小，清理 ECH 缓存。

XrayR 自身的生命周期和热重载补丁保持不变；分流器按新版 stats 和
GeoData 排除规则接口适配。Hysteria2 入站继续显式设置 `h3` ALPN。

## 兼容性与验证

服务端文件证书配置无需因本次升级修改，`RejectUnknownSni` 省略时仍为 false。
`service/controller/core_compat_test.go` 验证文件证书路径、不同域名的 SNI 握手、
Vision 用户账号及 Hysteria2 ALPN/认证参数，并通过实际 Hysteria2 TCP 转发
检查认证、XrayR 分流器和数据完整性。
此测试中的跳过证书验证由 Go TLS 测试客户端执行，不代表新版 Xray 客户端
接受 `allowInsecure`；本次没有修改客户端。

`service/controller/outbound_compat_test.go` 验证自动生成出站及旧版 JSON 的
各项域名解析策略、默认值、新格式和旧字段优先级；检查旧字段不产生弃用警告，
且无效策略仍被拒绝。
此兼容补丁复测三轮通过，Hysteria2、证书和用户配置回归通过；XrayR 全包
编译、controller 静态检查及 Linux amd64 构建通过。内核配置测试排除
GeoData 用例后通过（缺少 `resources/geoip.dat`、`geosite.dat`）。
完整 `go vet ./infra/conf` 仍报告上游原有的 legacy reverse 返回后的不可达代码；
核对上游原版后保留该实现，排除 unreachable 检查的其余静态检查通过。

已用 Go 1.27.3 复测 XrayR 编译和功能、Windows/Linux amd64 构建，
以及 DNS、入/出站、Mux、超时读取、Hysteria、TLS 和 XHTTP 本机回归测试。
上游 VLESS TLS/XTLS Vision 的实际数据传输测试通过。
Windows 上游 Unix socket 测试失败，公网 DNS 测试未作为离线验收依据；
本次未连接生产面板、未部署或重启服务，也未进行生产环境客户端端到端验收。

临时上游工作树、升级前备份及验证二进制放在 XrayR 仓库的 `.tmp-xray/`，
该目录已忽略，不进入提交。

## v26.10.10 同步验证（历史记录）

- 通过旧基线、本地源码、新标签的三方合并保留现有补丁及未提交修复；
  与上游无重叠的原文件保持不变，新增上游文件和未打补丁的更新文件核对一致
  （统一文本换行，不要求原文件缺失的末尾换行）。
- XrayR 的流量、限速、用户增删/304 重试、异常日志、旧 freedom 配置、
  文件证书 SNI、VLESS Vision 实际传输及计数、Hysteria2 实际传输回归三轮通过。
- 新版 Lua DNS/路由、配置解析及 GeoData Lua 绑定离线用例三轮通过；
  DNS 关闭同时释放脚本池和上游客户端、Hysteria 已关闭实例与缓存锁竞争、
  TLS 根证书策略新增回归通过。Lua、TLS、Mux、QUIC、MASQUE 和 WireGuard
  的本机单元测试通过。
- 全仓编译检查、关键包静态检查及 Windows/Linux amd64 构建通过；
  保持 Go 1.27.1 和 Actions 1.27.x。
- 本地没有 `resources/geoip.dat`、`geosite.dat`，依赖完整数据文件的用例
  因缺少文件失败，未作为通过项；公网 DNS、外部面板及生产部署不作为本机验收。
- 此次仅本地同步，不提交、推送、打 tag 或重启生产服务。

## v26.10.21 同步验证（历史记录）

- 通过 v26.10.10 基线、本地补丁、v26.10.21 官方源码三方同步；
  采用上游新的根证书依赖 `x509roots/fallback@20261020153306-9f2b28d4331a`，
  并使用 Go 1.27.3 的 X.509 安全修复。不能仅修改内核版本号。
- 使用上游 Vision TLS 缓冲区适配，兼容 Go 1.27.3 的 `rawInput` 指针变化；
  不回退为旧版不安全内存访问。VLESS TLS/XTLS Vision、SOCKS TCP/UDP 和
  UDP 路由实际传输三轮通过；XrayR Vision 实际传输及精确流量计数三轮通过。
- Hysteria 使用上游可取消的客户端/流锁、认证请求上下文及失败资源释放；
  本地空闲清理、证书监视器关闭、10 秒 keepalive、可停止周期任务继续保留。
  对应回归测试适配锁结构，新增 TCP/UDP 等待锁时响应取消的测试。
- TLS/REALITY keylog 新文件使用上游 `0600` 权限，同时保留本地文件复用和关闭。
  MASQUE/XDRIVE 新调用适配本地 XMUX 指针参数，避免复制 protobuf 内部锁。
  DNS 关闭回归适配上游提前编译脚本的生命周期，仍检查脚本池及客户端都已释放。
- 当前使用的 VLESS Vision、Hysteria2 入站与 freedom/SOCKS 出站无需改配置；
  旧 freedom `domainStrategy` 静默兼容保持不变。文件证书域名与客户端 SNI
  不同的服务端握手测试通过，`RejectUnknownSni` 默认值未改变。
  不恢复 Xray 客户端的 `allowInsecure` JSON 参数。
- 若另行使用 Lua DNS/路由或 FinalMask 脚本，需要遵守新版沙箱及脚本文件规则；
  不再支持 DNS/路由 `scriptInline`。XDRIVE 新增 VLESS 加密/Mux 等校验，
  与上述常用协议配置无关。
- 合并并复测 Dependabot #31–#34：go-redis v9.23.0、gocache Redis store v4.2.12、
  x/crypto v0.58.0、x/net v0.61.0；重叠依赖采用较新版本。
- XrayR 全包编译检查、关键包静态检查、流量/限速/用户生命周期/日志/出站兼容
  三轮回归通过。Lua、TLS、Hysteria、MASQUE、SOCKS、WireGuard、TUN 和
  XDRIVE 本机单元测试通过；DNS/路由离线脚本及 XMUX 回归三轮通过。
  Go 1.27.3 的 Windows amd64/386、Linux amd64/arm64、Darwin amd64/arm64
  六平台构建通过，二进制构建信息确认使用新版内核及根证书依赖。
- GeoData 文件依赖的用例仍缺少 `resources/geoip.dat`、`geosite.dat`，未计为通过；
  XHTTP Unix socket 用例在 Windows 上失败，未改写上游平台行为。
  配置解析测试通过；其上游 legacy reverse 不可达代码问题仍保留，运行时仅
  对该批配置测试关闭 vet，XrayR 关键包 `go vet` 正常通过。
- 未修改面板、未部署或重启生产服务；验证完成后发布 XrayR `v1.0.6` tag，
  不移动或覆盖旧 tag。

## v26.10.31 同步验证

- 通过 v26.10.21 官方基线、本地源码和 v26.10.31 标签三方同步全部 157 个
  上游变更文件；仅 `go.mod` 和 `infra/conf/xray.go` 有本地重叠，自动合并无冲突。
  资源清理、日志、流量/限速及旧 freedom 配置兼容补丁继续保留。
- 采用上游默认关闭 TCP 监听 MPTCP 的安全更新（CVE-2026-98432），覆盖
  未配置 sockopt 和空 sockopt 两种情况。显式 `tcpMptcp: true` 仍能启用，
  不能将更新内核程序视为修复 Linux 内核；服务器仍应安装操作系统安全补丁。
  Hysteria2 的 QUIC/UDP 不受这一 TCP 默认值改变影响。
- XrayR 的 `panel/panel.go` 自行组装 App 列表，单独同步上游入站最后启动的
  顺序修复，确保 DNS/路由脚本池就绪后再处理连接。新增可稳定复现旧顺序
  空指针的启动回归测试，修复后连续 10 轮通过；没有修改 SSPanel 面板代码。
- 采用上游 freedom `blockDelay` 对 DispatchLink 入站的关闭修复、DNS 响应
  缓冲区边界保护、QUIC 嗅探 CRYPTO 连续性检查、WebSocket 正常关闭处理，
  以及 XHTTP HTTP/2 参数、Windows 绑定和 Darwin keepalive 等修复。
- 依赖同步 go-proxyproto v0.16.0；Go 最低版本、本机工具链、Actions/Docker
  继续使用 1.27.3，保留 v26.10.21 的根证书安全更新。
- 当前 VLESS Vision/Hysteria2 入站、freedom/SOCKS 出站及服务端文件证书配置
  无需迁移；旧 freedom `domainStrategy` 仍静默兼容。若另行使用旧 freedom
  `fragment`/`noises`，上游新增迁移到 FinalMask 的警告，本次未抑制这些警告。
- 若使用内核 GeoData 自动更新，采用上游 HTTPS、`.dat` 扩展名、256 MiB
  下载/解压限制、最多 100 个资源及至少一分钟更新间隔；普通本地 GeoData
  文件不要求改名。Lua 文件扩展名按配置路径检查，不再先解析符号链接目标。
- XrayR 全包编译检查、关键包 vet、Vision 实际传输及精确计数、Hysteria2、
  文件证书、SOCKS TCP/UDP/路由、VLESS blockDelay、流量/限速/用户生命周期、
  日志、旧 freedom 配置和 DNS/路由脚本离线回归通过。
  Lua、GeoData 下载、TLS、Hysteria、MASQUE、SOCKS、WireGuard、TUN 和
  XDRIVE 单元测试通过；依赖校验及上游未打补丁文件一致性校验通过。
  Go 1.27.3 的 Windows amd64/386、Linux amd64/arm64、Darwin amd64/arm64
  六平台构建通过；构建信息确认使用本地 v1.261031.0 内核及 go-proxyproto v0.16.0。
- 新增 MPTCP 默认值回归，先建立启用 MPTCP 的正向对照连接，再检查未配置/
  空 sockopt 的监听不使用 MPTCP。Windows 不支持正向对照，因此明确跳过，
  不将 TCP 回退误报为安全测试通过；Linux 运行时验收仍需支持 MPTCP 的环境。
  包含该回归的 Linux amd64 测试程序已交叉编译通过。
  本机 Docker Linux 引擎未运行，未启动它。
- GeoData 数据文件、公网 DNS、Windows Unix socket 和生产部署不作为
  本机完整验收；配置测试关闭上游原有 legacy reverse unreachable 的 vet，
  XrayR 自身关键包 vet 正常通过。
- 升级前源码备份在 `.tmp-xray/local-before-v26.10.31`，临时文件仍仅位于
  XrayR 目录；验证完成后提交并推送 XrayR `v1.0.7` tag，未修改 SSPanel
  面板、未部署或重启生产服务，不移动或覆盖旧 tag。

## v26.11.9 同步验证

- 通过 `v26.10.31` 官方基线、本地源码和 `v26.11.9` 标签三方同步全部上游变更文件；
  保留资源清理、日志、流量/限速、XMUX 指针参数及旧 freedom 配置兼容补丁，
  纳入上游 `utls`（Chrome 155+ 默认指纹）、`reality`、`mux.cool` `MutexWriter`/并发上限、
  入站启动失败清理、Freedom `finalRules` 及 XDRIVE 传输优化。
- 保留 `v26.10.21` 引入的 `x509roots/fallback` 根证书依赖及 Go `1.27.4`。
- 同步新增：`worker.go` 在关闭活动入站连接时同时取消连接上下文，
  `freedom.go` `blackhole` 响应 `ctx.Done()` 立即中断，避免停机等待。
- 同步恢复 XrayR 默认 `ConnectionConfig.ConnIdle` 为 `300` 秒（`panel/defaultConfig.go`
  及 `release/config/config.yml.example`），并实现停机立即取消挂起面板请求、
  单次有限超时补报流量与快速退出。
- 升级前源码备份在 `.tmp-xray/local-before-v26.11.9`；合并 Dependabot PR #37–#41
  后发布 XrayR `v1.0.8` tag。
