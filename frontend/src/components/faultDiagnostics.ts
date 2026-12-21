import { getLauncherApi, normalizeApiError, sanitizeErrorMessage } from "../api/client";
import type { EnhancementToolId } from "../domain/types";
import type { UiErrorNotice, UiRecoveryAction } from "../stores/uiStore";

export type FaultCategory =
  | "defender"
  | "vcredist"
  | "checksum"
  | "rate_limit"
  | "auth"
  | "network"
  | "permission"
  | "file_locked"
  | "missing_path"
  | "unknown";

export type FaultScope =
  | "tool"
  | "launch"
  | "cover"
  | "metadata"
  | "import"
  | "backup"
  | "cloud"
  | "steam"
  | "general";

export interface FaultClassificationInput {
  error?: unknown;
  code?: string;
  kind?: string;
  message?: string;
  details?: string;
  scope?: FaultScope;
  targetPath?: string;
}

export interface FaultDiagnosis {
  category: FaultCategory;
  summary: string;
  steps: string[];
  suggestedActions: UiRecoveryAction[];
}

export const ENHANCEMENT_TOOL_META: Record<
  EnhancementToolId,
  {
    name: string;
    executable: string;
    sizeHint: string;
    downloadNote: string;
  }
> = {
  localeEmulator: {
    name: "Locale Emulator",
    executable: "LEProc.exe",
    sizeHint: "约 154 KB",
    downloadNote: "通过多源镜像下载官方压缩包并校验 SHA-256，不修改系统注册表。"
  },
  magpie: {
    name: "Magpie",
    executable: "Magpie.exe",
    sizeHint: "约 10 MB",
    downloadNote: "通过多源镜像下载官方便携包并校验 SHA-256，使用独立配置目录。"
  },
  lunaTranslator: {
    name: "LunaTranslator",
    executable: "LunaTranslator.exe",
    sizeHint: "约 67 MB",
    downloadNote: "通过多源镜像下载官方压缩包并校验 SHA-256；若被杀软/Defender 拦截请将工具目录加入白名单。"
  }
};

const VC_REDIST_URL = "https://learn.microsoft.com/zh-cn/cpp/windows/latest-supported-vc-redist";

function extractWindowsPathFromText(text: string): string {
  const fileMatch = text.match(
    /\b([A-Za-z]:\\[^\r\n"'<>|?*，。；、（）【】]+?\.[A-Za-z0-9]{1,8})(?=[\s"'<>|?*，。；、（）【】]|$)/
  );
  if (fileMatch?.[1]) {
    return fileMatch[1].trim();
  }
  const dirMatch = text.match(/\b([A-Za-z]:\\[^\s"'<>|?*，。；、（）【】]+)/);
  if (!dirMatch?.[1]) return "";
  return dirMatch[1].replace(/[.,;:)\]）】]+$/, "").trim();
}

function openFolderAction(targetPath?: string): UiRecoveryAction | null {
  const trimmed = targetPath?.trim();
  if (!trimmed) return null;
  const folder = trimmed.replace(/[\\/][^\\/]+\.[a-z0-9]{1,8}$/i, "") || trimmed;
  return {
    label: "打开目录",
    variant: "secondary",
    run: async () => {
      await getLauncherApi().window.openPath(folder);
    }
  };
}

/**
 * Classifies an error into a high-frequency Windows Galgame launcher fault category
 * and returns plain Chinese guidance steps + optional one-click remediation actions.
 */
export function classifyFault(input: FaultClassificationInput): FaultDiagnosis {
  const normalized = input.error ? normalizeApiError(input.error) : null;
  const code = input.code || normalized?.code || "";
  const kind = input.kind || normalized?.kind || "";
  const rawDetails = `${input.details || ""} ${input.message || ""} ${normalized?.message || ""}`;
  const combined = `${code} ${kind} ${rawDetails}`.toLowerCase();
  const resolvedPath =
    input.targetPath?.trim() ||
    normalized?.path?.trim() ||
    extractWindowsPathFromText(rawDetails);
  const folderAct = openFolderAction(resolvedPath);

  if (
    /runtime-quarantined-or-missing|defender|quarantine|antivirus|virus|wacatac|杀软|隔离|白名单/.test(
      combined
    )
  ) {
    return {
      category: "defender",
      summary: "文件可能被 Windows Defender 或杀毒软件误报拦截或隔离。",
      steps: [
        "打开 Windows 安全中心「保护历史记录」，恢复并允许被拦截的文件或目录",
        "将工具目录或游戏安装目录加入杀软白名单（排除项）后重试",
        "也可直接点击「选择已有程序」绑定本机已解压的工具"
      ],
      suggestedActions: folderAct ? [folderAct] : []
    };
  }

  if (
    /magpie_exited_early|vc\+\+|vcruntime|msvcp|redistributable|运行库|0xc0000135|0xc000007b|win10 1903/.test(
      combined
    )
  ) {
    return {
      category: "vcredist",
      summary: "程序启动后立即退出，通常是因为缺少 VC++ 2015-2022 (x64) 运行库或系统版本过低。",
      steps: [
        "下载并安装 Microsoft Visual C++ 2015-2022 Redistributable (x64)",
        "如使用 Magpie，请确认系统为 Windows 10 1903 及以上版本",
        "安装运行库后重启启动器再尝试启动"
      ],
      suggestedActions: [
        {
          label: "下载 VC++ 运行库",
          variant: "secondary",
          run: () => getLauncherApi().window.openExternalUrl(VC_REDIST_URL)
        }
      ]
    };
  }

  if (/sha-?256|checksum|mismatch|zipslip|zip 损坏|压缩包损坏|校验失败/.test(combined)) {
    return {
      category: "checksum",
      summary: "下载文件校验未通过，可能是传输中断或镜像返回了异常内容。",
      steps: [
        "直接点击「重试」会自动切换其他备用镜像源",
        "若多次重试失败，可手动下载官方压缩包后使用「导入本地包」"
      ],
      suggestedActions: []
    };
  }

  if (/429|rate_limited|rate[_ -]?limit|too many requests|限流/.test(combined)) {
    return {
      category: "rate_limit",
      summary: "请求过于频繁，暂时触发了数据源的频率限制（HTTP 429）。",
      steps: [
        "等待 30–60 秒后再点击重试",
        "可在设置「资料源与封面」中调整优先级或配置自建聚合网关"
      ],
      suggestedActions: []
    };
  }

  if (
    /401|403|unauthorized|forbidden|auth_failed|provider_auth_failed|invalid api key|api key|隐私|private/.test(
      combined
    )
  ) {
    return {
      category: "auth",
      summary: "接口鉴权失败（API Key 无效、缺失，或目标账号隐私未公开）。",
      steps: [
        "检查对应设置的 API Key / 访问令牌是否填写正确且未过期",
        "若读取 Steam 游戏列表，请确认 Steam 个人资料与游戏详情已设为公开"
      ],
      suggestedActions: []
    };
  }

  if (
    /access is denied|permission denied|requires elevation|elevation|740|eacces|eperm|权限不足|拒绝访问|以管理员/.test(
      combined
    )
  ) {
    return {
      category: "permission",
      summary: "当前没有足够权限访问或写入目标目录/程序。",
      steps: [
        "避免将游戏或工具放在系统受保护目录（如 C:\\Program Files）或只读目录",
        "若游戏需要提权运行，可在「编辑资料」中开启「以管理员身份启动」"
      ],
      suggestedActions: folderAct ? [folderAct] : []
    };
  }

  if (
    /used by another process|being used by|sharing violation|file locked|文件占用|被占用|正被其他程序/.test(
      combined
    )
  ) {
    return {
      category: "file_locked",
      summary: "目标文件或目录正被其他程序占用（如游戏本体、资源管理器或云盘同步客户端）。",
      steps: [
        "先关闭正在运行的游戏或打开了该目录的窗口",
        "若正在操作虚拟光驱 ISO，关闭占用盘符的窗口后再试"
      ],
      suggestedActions: []
    };
  }

  if (
    /missing-working-directory|missing-executable|enoent|no such file|cannot find the file|does not exist|路径不存在|文件不存在|找不到/.test(
      combined
    )
  ) {
    return {
      category: "missing_path",
      summary: "目标文件或目录已不存在、被移动或外置磁盘盘符已改变。",
      steps: [
        "确认游戏目录或可执行文件仍在当前磁盘位置",
        "通过「选择已有程序」或「编辑资料」重新绑定正确路径"
      ],
      suggestedActions: folderAct ? [folderAct] : []
    };
  }

  if (
    /timeout|timed out|deadline exceeded|econnrefused|enotfound|eof|tls|ssl|connection reset|dial tcp|network|proxy|err_network|all_sources_failed|国内源|镜像|超时|代理|网络/.test(
      combined
    )
  ) {
    return {
      category: "network",
      summary: "网络连接超时或当前网络无法连通远程数据源。",
      steps: [
        "检查本机网络或系统代理（Clash / v2ray 等）是否正常可用",
        "下载增强工具如遇网络阻断，可改用「导入本地包」或绑定本机已有程序",
        "确认网络恢复后点击重试"
      ],
      suggestedActions: []
    };
  }

  return {
    category: "unknown",
    summary: "",
    steps: [],
    suggestedActions: folderAct ? [folderAct] : []
  };
}

/** Formats a sanitized plain-text diagnostic report suitable for clipboard copy. */
export function formatDiagnosticReport(notice: UiErrorNotice): string {
  const lines: string[] = [
    `标题：${notice.title}`,
    notice.code ? `错误码：${notice.code}` : "",
    `说明：${sanitizeErrorMessage(notice.guidance)}`
  ];
  if (notice.diagnosticContext) {
    lines.push(`上下文：${sanitizeErrorMessage(notice.diagnosticContext)}`);
  }
  if (notice.details) {
    lines.push(`技术详情：${sanitizeErrorMessage(notice.details)}`);
  }
  lines.push(`时间：${new Date().toISOString()}`);
  return lines.filter(Boolean).join("\n");
}
