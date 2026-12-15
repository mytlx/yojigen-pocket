import { useEffect, useRef, useState } from "preact/hooks";
import { CheckCircle2, AlertCircle, ExternalLink } from "lucide-preact";
import { Settings, Updater, events, type DoctorItem, type UpdateSnapshot } from "../mygo";
import { renderMarkdown } from "../shared/markdown";
import { formatLocalTime } from "../shared/time";
import type { SectionProps } from "./app";
import { Button, Row, Section, Segmented, Toggle } from "./ui";

function formatSize(bytes?: number): string {
  if (!bytes || bytes <= 0) return "";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${Math.max(1, Math.round(bytes / 1024))} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export function About({ info, config, update, arg, flash, navigate }: SectionProps) {
  const [doctor, setDoctor] = useState<DoctorItem[]>([]);
  const [upd, setUpd] = useState<UpdateSnapshot | null>(null);
  const [adhoc, setAdhoc] = useState(false);
  const [confirmReset, setConfirmReset] = useState(false);
  const [cleared, setCleared] = useState(false);
  const [problem, setProblem] = useState("");
  const autoChecked = useRef(false);

  const checkDoctor = () => void Settings.doctor().then(setDoctor);

  useEffect(() => {
    checkDoctor();
    void Updater.state().then(setUpd);
    if (info.platform === "darwin") {
      void Settings.permissions().then((p) => setAdhoc(!!p?.adhoc));
    }
    const offUpdate = events.updateChanged.on(setUpd);
    window.addEventListener("focus", checkDoctor);
    return () => {
      offUpdate();
      window.removeEventListener("focus", checkDoctor);
    };
  }, [info.platform]);

  useEffect(() => {
    if (arg === "check" && !autoChecked.current) {
      autoChecked.current = true;
      void Updater.check(true).then(setUpd);
    } else if (arg !== "check") {
      autoChecked.current = false;
    }
  }, [arg]);

  const reset = (kind: string) => {
    setProblem("");
    void Settings.resetPermission(kind).then(checkDoctor, (e: Error) => setProblem(e.message));
  };

  const status = upd?.status ?? "idle";
  const mode = upd?.mode ?? "dev";
  const versionLabel = info.version ? `v${info.version}` : "开发版";
  const pkgBytes = upd?.deltaSize && upd.deltaSize > 0 ? upd.deltaSize : upd?.archiveSize;
  const pkgLabel = pkgBytes ? `${upd?.deltaSize ? "增量 " : ""}${formatSize(pkgBytes)}` : "";
  const pct = upd?.totalBytes && upd.totalBytes > 0
    ? Math.min(100, Math.round(((upd.downloadedBytes ?? 0) / upd.totalBytes) * 100))
    : 0;
  const lastCheckText = upd?.lastCheckAt ? `上次检查：${formatLocalTime(upd.lastCheckAt)}` : "";

  const statusDescription = (() => {
    switch (status) {
      case "checking":
        return "正在检查新版本…";
      case "up_to_date":
        return ["已是最新版本", lastCheckText].filter(Boolean).join(" · ");
      case "available": {
        const parts = [`发现新版本 v${upd?.latestVersion}`];
        if (upd?.releaseDate) parts.push(`发布于 ${formatLocalTime(upd.releaseDate)}`);
        if (mode === "manual") parts.push("当前安装目录无写入权限，请前往发布页下载覆盖安装");
        else if (mode === "dev") parts.push("开发版不支持原地替换，可前往发布页下载正式版");
        return parts.join(" · ");
      }
      case "downloading":
        return `正在下载 v${upd?.latestVersion}（${upd?.usingDelta ? "增量补丁" : "完整包"}）· ${formatSize(upd?.downloadedBytes) || "0 B"}${upd?.totalBytes ? ` / ${formatSize(upd.totalBytes)} (${pct}%)` : ""}`;
      case "installing":
        return "正在校验 Ed25519 签名并安装更新…";
      case "ready":
        return `新版本 v${upd?.latestVersion} 已下载并安装就绪，重启即可生效（也可稍后重启，下次启动自动使用新版本）`;
      case "error":
        return lastCheckText || "检查或安装更新时出现问题";
      default:
        return [
          `基于 mygo 构建（${info.platform}/${upd?.arch || ""}）`.replace("/)", ")"),
          mode === "manual" ? "只读目录（仅支持检查与跳转下载）" : mode === "dev" ? "开发模式" : "",
          lastCheckText,
        ].filter(Boolean).join(" · ");
    }
  })();

  const startCheck = () => {
    void Updater.check(true).then(setUpd, (e: Error) => flash(e.message, true));
  };

  const startDownload = () => {
    void Updater.downloadAndInstall().catch((e: Error) => flash(e.message, true));
  };

  const skipCurrent = () => {
    if (!upd?.latestVersion) return;
    void Updater.skipVersion(upd.latestVersion).then((next) => {
      setUpd(next);
      flash(`已忽略 v${upd.latestVersion}，后台不再自动提醒`);
    });
  };

  const openRelease = () => {
    const url = upd?.releaseUrl || "https://github.com/mytlx/yojigen-pocket/releases";
    void Updater.openURL(url).catch((e: Error) => flash(e.message, true));
  };

  const showNotes = !!upd?.releaseNotes && (status === "available" || status === "downloading" || status === "installing" || status === "ready");
  const mirrorURL = config.plugins.mirrorUrl?.trim();

  return (
    <>
      <Section title="软件更新">
        <div class="st-update-box">
          <Row
            label={
              <span class="st-inline">
                <span>Yojigen Pocket {versionLabel}</span>
                {config.update.channel === "beta" && <span class="st-update-tag">测试版通道</span>}
                {upd?.latestVersion && upd.skippedVersion === upd.latestVersion && status === "available" && (
                  <span class="st-update-tag is-muted">已忽略</span>
                )}
              </span>
            }
            description={statusDescription}
            error={status === "error" ? upd?.error : undefined}
          >
            <span class="st-inline">
              {status === "checking" && (
                <>
                  <Button disabled>检查中…</Button>
                  <Button onClick={() => void Updater.cancel()}>取消</Button>
                </>
              )}
              {status === "downloading" && (
                <Button onClick={() => void Updater.cancel()}>取消</Button>
              )}
              {status === "installing" && (
                <Button disabled>安装中…</Button>
              )}
              {status === "ready" && (
                <Button primary onClick={() => void Updater.relaunch()}>立即重启更新</Button>
              )}
              {status === "available" && mode === "self" && (
                <>
                  <Button primary onClick={startDownload}>
                    下载并安装{pkgLabel ? ` (${pkgLabel})` : ""}
                  </Button>
                  {upd?.skippedVersion !== upd?.latestVersion && (
                    <Button onClick={skipCurrent}>忽略此版本</Button>
                  )}
                  {upd?.releaseUrl && (
                    <Button title="在浏览器中打开发布页" onClick={openRelease}>
                      <ExternalLink size={13} />
                    </Button>
                  )}
                </>
              )}
              {status === "available" && mode !== "self" && (
                <>
                  <Button primary onClick={openRelease}>前往下载页</Button>
                  {upd?.skippedVersion !== upd?.latestVersion && (
                    <Button onClick={skipCurrent}>忽略此版本</Button>
                  )}
                </>
              )}
              {(status === "idle" || status === "up_to_date" || status === "error") && (
                <Button onClick={startCheck}>检查更新</Button>
              )}
            </span>
          </Row>

          {(status === "downloading" || status === "installing") && (
            <div class={`st-progress${status === "installing" || !upd?.totalBytes ? " is-busy" : ""}`}>
              <span style={status === "downloading" && upd?.totalBytes ? { width: `${pct}%` } : undefined} />
            </div>
          )}

          {showNotes && (
            <div class="st-update-notes-wrap">
              <div
                class="st-update-notes"
                dangerouslySetInnerHTML={{ __html: renderMarkdown(upd!.releaseNotes!) }}
                onClick={(e) => {
                  const link = (e.target as HTMLElement | null)?.closest("a");
                  if (!link) return;
                  const href = link.getAttribute("href");
                  if (!href) return;
                  e.preventDefault();
                  void Updater.openURL(href).catch((err: Error) => flash(err.message, true));
                }}
              />
              {info.platform === "darwin" && adhoc && (
                <div class="st-update-hint">
                  提示：当前版本使用临时签名，更新后若系统权限失效，可在下方「环境检查」点击对应权限的“重置”重新授权。
                </div>
              )}
            </div>
          )}
        </div>

        <Row label="自动检查更新" description="在后台定期检查是否有新版本发布">
          <Toggle
            label="自动检查更新"
            checked={config.update.autoCheck}
            onChange={(v) => update((c) => (c.update.autoCheck = v))}
          />
        </Row>

        {config.update.autoCheck && (
          <Row label="检查频率" description="启动后延迟检查，并按此周期在后台静默检查">
            <Segmented
              value={String(config.update.intervalHours || 24)}
              options={[
                { value: "24", label: "每天" },
                { value: "72", label: "每 3 天" },
                { value: "168", label: "每周" },
              ]}
              onChange={(v) => update((c) => (c.update.intervalHours = Number(v)))}
            />
          </Row>
        )}

        {mode === "self" && (
          <Row label="后台自动下载" description="发现新版本后静默下载并安装，下次启动时自动生效，不会打断当前使用">
            <Toggle
              label="后台自动下载"
              checked={config.update.autoDownload}
              onChange={(v) => update((c) => (c.update.autoDownload = v))}
            />
          </Row>
        )}

        <Row label="更新通道" description="稳定版只接收正式发布；测试版可提前体验预发布版本（Beta / RC）">
          <Segmented
            value={config.update.channel === "beta" ? "beta" : "stable"}
            options={[
              { value: "stable", label: "稳定版" },
              { value: "beta", label: "测试版" },
            ]}
            onChange={(v) => update((c) => (c.update.channel = v))}
          />
        </Row>

        <Row
          label="GitHub 下载镜像"
          description={mirrorURL ? `已启用加速镜像：${mirrorURL}（与扩展商店、离线词库共用，失败自动回退直连）` : "当前直连 GitHub；下载较慢时可在扩展商店设置中配置加速镜像"}
        >
          <Button onClick={() => navigate("extensions", "source")}>去配置</Button>
        </Row>
      </Section>

      <Section>
        <Row label="配置目录" description={info.paths.home}>
          <Button onClick={() => void Settings.openFolder("home")}>打开</Button>
        </Row>
      </Section>

      <Section title="环境检查" description={problem || "脚本需要的解释器和系统权限。"} actions={<Button onClick={checkDoctor}>重新检查</Button>}>
        {doctor.map((d) => (
          <div class="st-doctor" key={d.title}>
            {d.ok ? <CheckCircle2 size={17} class="st-ok" /> : <AlertCircle size={17} class="st-warn" />}
            <div class="st-item-text">
              <div class="st-row-label">{d.title}</div>
              <div class="st-row-desc">{d.detail}</div>
            </div>
            {d.action === "accessibility" && (
              <span class="st-inline">
                <Button onClick={() => void Settings.openAccessibility()}>去授权</Button>
                <Button title="清掉系统里旧的授权记录，然后重新授权" onClick={() => reset("accessibility")}>重置</Button>
              </span>
            )}
            {d.action === "screen" && (
              <span class="st-inline">
                <Button onClick={() => void Settings.openScreenCapture()}>去授权</Button>
                <Button title="清掉系统里旧的授权记录，然后重新授权" onClick={() => reset("screen")}>重置</Button>
                <Button onClick={() => void Settings.relaunch()}>重启应用</Button>
              </span>
            )}
            {d.action === "automation" && (
              <span class="st-inline">
                <Button onClick={() => void Settings.openAutomation()}>去授权</Button>
                <Button title="清掉系统里旧的授权记录，下次用系统命令时系统会重新问" onClick={() => reset("automation")}>重置</Button>
              </span>
            )}
            {d.action === "disk" && (
              <span class="st-inline">
                <Button onClick={() => void Settings.openFullDisk()}>去授权</Button>
                <Button onClick={() => void Settings.relaunch()}>重启应用</Button>
              </span>
            )}
          </div>
        ))}
      </Section>

      <Section title="重置">
        <Row label="清空使用记录" description="排序回到初始状态，固定的项目会保留">
          <Button
            onClick={() => {
              void Settings.clearUsage();
              setCleared(true);
            }}
          >
            {cleared ? "已清空" : "清空"}
          </Button>
        </Row>
        <Row label="恢复默认设置" description="脚本、扩展和片段不受影响">
          {confirmReset ? (
            <span class="st-inline">
              <Button onClick={() => setConfirmReset(false)}>取消</Button>
              <Button
                danger
                onClick={() => {
                  setConfirmReset(false);
                  void Settings.reset().then((v) => update((c) => Object.assign(c, v.config)));
                }}
              >
                确定恢复
              </Button>
            </span>
          ) : (
            <Button onClick={() => setConfirmReset(true)}>恢复</Button>
          )}
        </Row>
      </Section>
    </>
  );
}
