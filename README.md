SDR 地球村 · 飞牛 fnOS 套件安装说明
========================================
版本：1.2.4（统一网关入口 /app/sdrworld，服务端口 8089）

包内容
------
SDR地球村-1.2.4-x86.fpk   适用于飞牛 NAS 的 x86 / x86_64 机型（N100/N305/J4125 等）
SDR地球村-1.2.4-arm.fpk   适用于飞牛 NAS 的 ARM 机型（如 RK3588 等）

确认架构
--------
飞牛 Web 界面 →「系统设置」→「关于本机」看处理器型号；或 SSH 执行 uname -m，
x86_64 选 x86 包，aarch64 / arm64 选 arm 包。

安装步骤
--------
1. 打开飞牛 fnOS 的 Web 管理界面；
2. 应用中心 →「手动安装 / 上传安装包」，选择对应架构的 .fpk 上传；
3. 安装位置按需选择（占用约 7MB，建议系统盘）；
4. 装好后桌面出现「SDR地球村」图标；首次启动约 1~2 秒。

两种打开方式（重点）
--------------------
■ 方式一：飞牛 App / 飞牛桌面（推荐）
   本版本已注册「飞牛 App WebUI 容器」与「统一网关」入口：
   · 手机端：打开飞牛 App → 应用 → 点「SDR地球村」，直接在 App 内打开收听；
   · 电脑端：飞牛桌面点图标，或直接访问 https://你的NAS域名/app/sdrworld
   · 走 NAS 系统域名与登录态，不用记 IP 和端口，HTTPS / FN Connect 远程访问也可用；
   · App 1.36.0 及以上支持自定义容器样式（深色导航栏、状态栏、可切换桌面模式）。

■ 方式二：局域网直连（备用）
   http://飞牛IP:8089/
   网关方式打不开时（例如较旧的 fnOS 版本），用这个地址访问，功能完全一致。

使用说明
--------
· SDR 接收机：1129 台，点击后新开页面打开该接收机网页（点页面里的电源/Start 即可收听）；
· 世界网络电台：685 个，点击即在底部直接播放；
· 国内 FM 电台：425 个（央广 / 省市广播 / 港台地区 / 网络音乐台），点击即播；
· 收藏与最近收听保存在 /vol1/@appdata/sdrworld/config.json，升级不丢；
· 顶部「检测当前列表」可重新测速，勾选「只看可用」筛掉不通的；
· 手机竖屏已做适配：频道标签、列表、播放条均可正常使用，快捷标签可横向滑动。

常见问题
--------
1) 应用中心提示“未签名 / 第三方应用”
   本包由官方 fnpack 工具生成（未做开发者签名），选择继续安装即可。
   注：飞牛 App 1.2.1202+ 存在第三方包安装校验问题，建议用 Web 网页端安装。

2) 统一网关入口打不开 / 显示 404
   ① 确认已安装 1.2.4 或更高版本（旧版本只有端口入口）；
   ② SSH 查看 /vol1/@appdata/sdrworld/info.log，正常应有两条：
        "port 8089 ready"
        "gateway socket ready: .../target/app.sock (prefix /app/sdrworld)"
      若只有第一条、后面跟着 "WARN: gateway socket NOT created"，
      说明应用用户对 target 目录不可写，执行：
        chown $(id -u sdrworld 2>/dev/null || echo 1000) /vol1/@appcenter/sdrworld
      然后在应用中心重启应用；
   ③ 仍不行就先用 http://飞牛IP:8089/ 访问（功能完全一致），并把日志发我。

3) 端口 8089 被占用
   1.2.4 起 cmd/main 从系统 service_port 读取端口，修改套件的
   /var/apps/sdrworld/manifest 里 service_port 后重启应用即可；
   注意 /var/apps/sdrworld/app/ui/config 中描述性 port 字段仅作参考。

4) 远程（外网）访问
   开启 FN Connect 后，用同一入口地址（/app/sdrworld）即可远程收听；
   直接端口方式如需外网访问，请自行做端口映射并注意安全。

5) 卸载保留数据
   收藏数据在 @appdata/sdrworld 下，卸载后如需彻底清理可手动删除该目录。

技术说明
--------
· 服务端为 Go 静态二进制（CGO 关闭，无系统依赖），同时监听：
  - Unix Socket：/var/apps/sdrworld/app.sock（供飞牛统一网关转发，前缀 /app/sdrworld）
  - TCP 端口：8089（局域网直连备用）
· 前端资源、节点库、电台库全部内嵌于二进制，断网也能打开界面；
· 内置本地转流代理（/app/sdrworld/p?u=），解决电台 CORS/Referer 限制；
· 日志：/vol1/@appdata/sdrworld/info.log。


AI生成
