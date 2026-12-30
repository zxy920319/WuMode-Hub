// No host names, credentials or arbitrary instructions from form fields.
// A website can consume the returned strings as plain text, or snapshot the
// examples at build time. The server and PC never share an agent session.
import preview from "./preview.json" with { type: "json" };

// Keep report text out of prompts. Only known enums, numbers and a UTC instant
// may cross this boundary, even when rendering a saved manifest.
export function scanStatus(file, tag) {
  const s = file.scan;
  if (s === undefined) return "unknown";
  if (!s || s.tag !== tag || s.file !== file.name || s.sha256 !== file.sha256 ||
      typeof s.reportHash !== "string" || !/^[a-f0-9]{64}$/.test(s.reportHash)) return "invalid";
  if (s.result === "not-scanned" && s.engine == null && s.version == null && s.utc == null) return s.result;
  if (
      !["Microsoft Defender Antivirus", "ClamAV"].includes(s.engine) ||
      typeof s.version !== "string" || !/^\d{1,8}(?:\.\d{1,8}){1,4}$/.test(s.version) ||
      typeof s.utc !== "string" || !/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$/.test(s.utc) ||
      !Number.isFinite(Date.parse(s.utc)) || new Date(s.utc).toISOString() !== s.utc.slice(0, -1) + ".000Z" ||
      !["no-detection", "detected", "error"].includes(s.result)) return "invalid";
  return s.result;
}

export const blocksInstall = (file, tag) => !["unknown", "not-scanned", "no-detection"].includes(scanStatus(file, tag));

export function createPlan(input, catalog = preview) {
  const { mode, language, notifications, cli, deck, network } = input;
  const t = (zh, en) => language === "zh" ? zh : en;
  const error = message => ({ error: message, steps: [] });
  if (!["zh", "en"].includes(language) ||
      !["local", "split", "existing", "desktop"].includes(mode) ||
      [notifications, cli, deck].some(value => typeof value !== "boolean") ||
      Object.keys(input).some(k => !["mode", "language", "notifications", "cli", "deck", "network"].includes(k))) {
    return error(t("请重新选择设备和服务。", "Check the device and service choices."));
  }
  const hosting = mode === "local" || mode === "split";
  if (mode === "split" ? !["lan", "tailscale"].includes(network) : network != null) {
    return error(t("仅分机部署需要选择局域网或 Tailscale。", "Choose LAN or Tailscale only for a separate server."));
  }
  if (!hosting && notifications) {
    return error(t("通知服务只能在部署 Hub 时添加。", "Add notifications on the machine hosting a new Hub."));
  }
  if (mode === "desktop" && (cli || !deck)) {
    return error(t("独立桌面模式只安装 Deck。", "Standalone desktop requires Deck only."));
  }
  if (mode === "existing" && !cli && !deck) {
    return error(t("请选择 CLI 或 Deck。只看网页可直接访问原 Hub，无需安装。",
      "Select CLI or Deck. For web access only, open the existing Hub without installing anything."));
  }

  const { hub, cli: agent, deck: desktop } = catalog.components;
  const missing = [hosting && !hub.selected && "Hub", cli && !agent.selected && "CLI",
    deck && !desktop.selected && "Deck"].filter(Boolean);
  const selected = [hosting && hub.selected, cli && agent.selected, deck && desktop.selected].filter(Boolean);
  const unsafe = selected.some(r => r.files.some(f =>
    (f.notifications === undefined || f.notifications === notifications) && blocksInstall(f, r.tag)));
  const notice = unsafe ? t("扫描发现风险、未完成或报告无法核验。暂停安装，核对下方文件。修复后重新获取清单。",
    "A scan flagged a risk, failed or could not be verified. Pause installation. Review the files below and obtain an updated manifest.") :
    missing.length ? missing.join(" / ") +
    t(" 缺少已核验的预发布包。仅检查环境和可用项，暂停相关安装。",
      " has no verified preview. Check prerequisites and available components only. Pause affected installs.") : "";
  const steps = [];
  function evidence(file, tag) {
    const status = scanStatus(file, tag);
    const label = {
      unknown: t("未提供报告，无法确认是否扫描", "No report supplied. Scan status unknown"),
      "not-scanned": t("发布者标明未扫描", "Publisher reports no scan"),
      invalid: t("报告无效或与文件不匹配，停止安装", "Invalid or mismatched report. Stop installation"),
      error: t("扫描未完成，停止安装", "Scan failed. Stop installation"),
      detected: t("发现风险，停止安装", "Risk detected. Stop installation"),
      "no-detection": t("本次未检出，仍有风险", "No detection in this scan. Risks remain"),
    }[status];
    const s = file.scan;
    const valid = status !== "unknown" && status !== "invalid";
    const summary = valid && status !== "not-scanned" ? [label, s.engine, s.version, s.utc].join(" · ") : label;
    const url = valid ? file.url + ".scan.json" : "";
    return { name: file.name, tag, hash: file.sha256, summary, url,
      text: summary + (url ? "\n" + url + "\n" + t("报告摘要 ", "Report digest ") + s.reportHash : "") };
  }
  function step(target, actions) {
    const script = "deploy/install/" + (target === "server" ? "setup-server.sh" : "setup.ps1");
    const title = {
      server: t("服务器", "Server"), computer: t("电脑", "Computer"),
      local: t("这台电脑", "This computer"),
    }[target];
    const parts = [
      notice || t("请在当前设备完成以下 WuMode 配置，仅处理列出的服务和必要依赖。先检查现有安装，保留数据、凭据和有效授权，遇到冲突先停下说明。",
        "Set up WuMode on this device only. Work only on the listed services and their prerequisites. Inspect existing installations first. Preserve data, credentials and valid grants. Stop on conflicts."),
      t("执行前核对官方发行来源、系统、架构、版本兼容性、SHA-256 和适用的签名信任。缺包、校验失败或无权时停止相关步骤，说明原因和可继续项。禁止跳过 TLS、提权或替我授权。密码和密钥只由我在本机受保护的入口输入。",
        "Before execution verify the official release, OS, architecture, compatibility, SHA-256 and applicable signature trust. Stop affected steps for missing artifacts, failed checks or missing access. Explain what can continue. Never bypass TLS, elevate privileges or approve access for me. I enter secrets locally in a protected prompt."),
      ...actions,
      ...(catalog.sha256 ? ["install.md", script].map(name => name + " · SHA-256 " + catalog.sha256[name]) : []),
      t("最后逐项报告实际版本、验证结果、受阻原因和下一步。隐去敏感信息，区分已安装、已连接和已验证。",
        "Report versions, checks, blockers and next steps per service. Redact sensitive details. Distinguish installed, connected and verified."),
    ];
    const services = [];
    if (target !== "computer") {
      services.push("Hub + Memory");
      if (notifications) services.push("Messenger + MQTT");
    }
    if (target !== "server") {
      if (cli) services.push("CLI + Skills");
      if (deck) services.push("Deck");
    }
    const reports = selected.flatMap(r => r.files.filter(f => r === hub.selected ?
      target !== "computer" && f.notifications === notifications : target !== "server").map(f => evidence(f, r.tag)));
    steps.push({ target, title, services, reports, text: parts.map((p, i) => (i + 1) + ". " + p).join("\n\n") });
  }

  const host = [];
  if (hosting) {
    host.push(mode === "split"
      ? t("这是私有服务器。检查 Linux amd64 或 arm64、Docker、Compose v2+、磁盘、端口和持久目录。仅通过",
          "This is my private server. Check Linux amd64 or arm64, Docker, Compose v2+, disk, ports and persistent storage. Allow access only over ") +
        (network === "lan" ? t("私有局域网", "my private LAN") : "Tailscale") +
        t(" 访问，不开放公网。", ". Never expose a public listener.")
      : t("在本机检查 Docker Linux 引擎、Compose v2+、架构、磁盘、端口和持久目录。仅绑定本机回环地址。",
          "Check the local Docker Linux engine, Compose v2+, architecture, disk, ports and persistent storage. Bind to loopback only."));
    host.push(t("检查 https://github.com/zxy920319/WuMode-Hub/releases 的实际附件和同版 install.md。只用明确支持此部署方式的已校验套件。只有源码时报告缺包，不自行构建、不猜下载地址。若发现现有 Hub，先核对身份，不新建第二套。",
      "Check actual assets at https://github.com/zxy920319/WuMode-Hub/releases and the matching install.md. Use only a verified kit supporting this mode. If only source is available, report a missing kit. Do not build or guess URLs. Verify any existing Hub before proceeding and never create a duplicate."));
    if (notice) host.push(t("只核对 Hub、PostgreSQL 和本地 Git Memory 的先决条件，保留现有实例。",
      "Check prerequisites for Hub, PostgreSQL and local Git Memory only. Preserve existing instances."));
    else host.push(t("按同版指南部署 Hub Core、PostgreSQL 和本地 Git Memory。引导我完成首次设置。验证首个项目、Memory 可写状态和索引一致性。仅在获准的新测试实例验证保存经验、重启、新会话按来源读回；未测请标明。",
      "Follow the matching guide for Hub Core, PostgreSQL and local Git Memory. Guide me through first setup. Verify the first project, Memory writability and index consistency. Only on an authorized fresh test instance verify a lesson survives restart and can be retrieved with its source in a new session. Flag untested steps."));
    if (notifications && notice) host.push(t("另核对 Messenger 与 MQTT 的容器要求。", "Also check container requirements for Messenger and MQTT."));
    else if (notifications) host.push(t("同时部署容器化 Messenger 和 MQTT Broker。使用配套的内部网络和独立凭据，不向公网发布端口。用合成数据验证通知读回与看板刷新，不向真实收件人发送消息。",
      "Also deploy Messenger and the MQTT broker in containers. Use their private network and separate credentials without public ports. Test notice retrieval and board refresh with synthetic data only. Do not message real recipients."));
    if (hub.selected) {
      host.push("Hub " + hub.selected.tag + " · " + catalog.contract + "\n" +
        hub.selected.files.filter(f => f.notifications === notifications)
          .map(f => f.arch + " · " + f.url + "\nSHA-256 " + f.sha256 + "\n" + evidence(f, hub.selected.tag).text).join("\n"));
    }
    if (mode === "split") {
      if (!notice) host.push(t("核验同版服务器脚本与套件摘要，解压后将目录、实例路径和本机私网 IPv4 填入下列变量。仅在受信私网并核对防火墙后执行。\n",
        "Verify the matching server script and kit hash. Extract the kit and set the directory, instance path and assigned private IPv4 locally. Check firewall policy before use on a trusted network.\n") +
        'bash setup-server.sh "$kit" "$instance" "$ip"' + (notifications ? " --notifications" : ""));
      if (!notice) host.push(t("只在验证成功后交给我电脑可访问的私有 HTTPS 地址、版本和证书指纹核对方式。不能给出 localhost、密钥或配对凭据。电脑连通性由电脑端另验。",
        "Only after verification, hand me the private HTTPS address reachable from the computer, version and how to verify the certificate fingerprint. Never hand off localhost, keys or pairing credentials. The computer must test connectivity independently."));
      step("server", host);
    }
  }

  const pc = [];
  if (mode !== "split" || cli || deck) {
    const options = mode === "local" ? "-Mode Local -Kit $zip -Sha256 $sha256"
      : mode === "desktop" ? "-Mode Desktop" : "-Mode Existing -Origin $origin -Fingerprint $fingerprint";
    const command = ".\\setup.ps1 " + options + (cli ? " -Cli" : "") + (deck ? " -Deck" : "") +
      (mode === "local" && notifications ? " -Notifications" : "");
    if (!notice) pc.push(t("按同版 install.md 核验 deploy/install/setup.ps1。将下列变量在本机设为已核对的值，有了可信脚本后用 PowerShell 7 x64 执行。已有兼容组件请复用，不调整系统执行策略。\n",
      "Verify deploy/install/setup.ps1 using the matching install.md. Set the variables locally from verified inputs. Use PowerShell 7 x64, reuse compatible components and preserve execution policy.\n") + command);
  }
  if (mode === "split" && (cli || deck)) {
    pc.push(network === "lan"
      ? t("从私有局域网验证服务器交接的地址。", "Verify the server handoff address over the private LAN.")
      : t("通过已授权的 Tailscale 网络验证服务器交接的地址。", "Verify the server handoff address over the authorized Tailscale network."));
  }
  if (mode === "existing" || (mode === "split" && (cli || deck))) {
    pc.push(t("仅接入已有 Hub，不安装或启动服务器，不要求 Docker。复用已核实的连接；缺少地址时请我在本机提供私有 HTTPS 地址，核对实例、证书指纹和版本。不接受回环地址作为远程服务器地址。连接失败时保留原绑定，不自动改绑。",
      "Connect to the existing Hub only. Do not install or start a server or require Docker. Reuse a verified connection or ask me locally for its private HTTPS address. Check the instance, certificate fingerprint and version. Reject loopback for a remote server. Preserve the binding on failure and never silently rebind."));
  }
  if (cli || deck) {
    pc.push(t("以下为 Windows x64 预览版。优先复用已兼容的组件，不降级。自签名不受信时停止并报告，不能自动导入证书。",
      "These previews target Windows x64. Reuse compatible components and never downgrade. Stop on an untrusted self-signature. Never auto-import certificates."));
    for (const id of [cli && "cli", deck && "deck"].filter(Boolean)) {
      const release = catalog.components[id].selected;
      if (!release) continue;
      const file = release.files[0];
      pc.push((notice ? t("仅核对附件", "Check asset only") : id === "cli" ? t("安装外部 AI 使用的 CLI", "Install CLI for the external AI")
        : t("检查 WebView2，安装 Deck 并验证启动", "Check WebView2, install Deck and verify launch")) +
        " · " + release.tag + " · " + file.url + "\nSHA-256 " + file.sha256 + "\n" + evidence(file, release.tag).text);
    }
    if (notice) pc.push(t("保留现有配置，暂不安装、改绑或配对。", "Preserve settings. Do not install, rebind or pair."));
    else if (mode !== "desktop") {
      pc.push(t("仅在 Hub 已验证可达时接入。由我核对指纹、设备和授权范围并亲自批准新授权。不要重复配对。",
        "Connect only after verifying Hub reachability. I check the fingerprint, device and scope and approve any new grant myself. Avoid duplicate pairing."));
      if (cli) pc.push(t("检测已选 AI 工具，说明费用及外发范围。按授权配置 Skills，用 wumode projects --access 核对路由，按项目验证 status、capabilities 和首个项目读取，再用新会话复查。未接入真实 AI 时不要报告通过。",
        "Check the selected AI tool, costs and data sharing. Configure Skills within scope. Verify routing with wumode projects --access, then status, capabilities and first-project access for the selected project. Recheck in a fresh session. Do not claim real AI access without testing it."));
      if (deck) pc.push(t("在 Deck 核对连接到同一工作区。", "Verify Deck opens the same workspace."));
    } else {
      pc.push(t("只验证独立桌面功能，不创建或绑定 Hub。", "Check standalone desktop functions only. Do not create or bind a Hub."));
    }
  }
  if (mode === "local") step("local", [...host, ...pc]);
  else if (pc.length) step("computer", pc);
  return { steps, error: null, notice };
}
