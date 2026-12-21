export class ApiError extends Error {
  readonly code: string;
  readonly kind?: string;
  readonly path?: string;
  readonly causeError?: unknown;

  constructor(
    message: string,
    options: { code?: string; kind?: string; path?: string; cause?: unknown } = {}
  ) {
    super(message);
    this.name = "ApiError";
    this.code = options.code || "API_ERROR";
    this.kind = options.kind;
    this.path = options.path;
    this.causeError = options.cause;
  }
}

export function sanitizeErrorMessage(raw: string): string {
  return raw
    .replace(/^Error invoking remote method '[^']+':\s*/i, "")
    .replace(/^Error:\s*/i, "")
    .replace(
      /([a-z][\w+.-]*:\/\/)(?:[^/\s@]+@)?([^/\s?#]+)([^\s?#]*)(?:\?[^\s#]*)?(?:#[^\s]*)?/gi,
      "$1$2$3"
    )
    .replace(/\b((?:api[_-]?key|token|password|passwd|secret|authorization|cookie)\s*[:=]\s*)([^\s,;&"']+)/gi, "$1[已隐藏]")
    .replace(/("(?:api[_-]?key|token|password|passwd|secret|authorization|x-api-key)"\s*:\s*")[^"]+(")/gi, "$1[已隐藏]$2")
    .replace(/\b(Bearer\s+)[^\s,;]+/gi, "$1[已隐藏]")
    .replace(/\bsk-[A-Za-z0-9_-]{16,}\b/g, "sk-[已隐藏]");
}

function parseStructuredTag(rawMsg: string): { cleanMsg: string; code?: string; kind?: string } {
  const match = rawMsg.match(/\[ERR:([A-Za-z0-9_-]+)(?::([A-Za-z0-9_-]+))?\]\s*/);
  if (!match) return { cleanMsg: rawMsg };
  const cleanMsg = rawMsg.replace(match[0], "").trim();
  return {
    cleanMsg,
    code: match[1] || undefined,
    kind: match[2] || undefined
  };
}

export function normalizeApiError(error: unknown, fallback = "请求后端服务失败"): ApiError {
  if (error instanceof ApiError) return error;
  if (error && typeof error === "object") {
    const record = error as Record<string, unknown>;
    const rawMsg =
      typeof record.message === "string" && record.message
        ? record.message
        : error instanceof Error
          ? error.message
          : String(error);
    const { cleanMsg, code: tagCode, kind: tagKind } = parseStructuredTag(rawMsg);
    const cleaned = sanitizeErrorMessage(cleanMsg) || fallback;
    return new ApiError(cleaned, {
      code: typeof record.code === "string" && record.code ? record.code : tagCode,
      kind: typeof record.kind === "string" && record.kind ? record.kind : tagKind,
      path: typeof record.path === "string" ? record.path : undefined,
      cause: error
    });
  }
  if (typeof error === "string") {
    const { cleanMsg, code, kind } = parseStructuredTag(error);
    const msg = sanitizeErrorMessage(cleanMsg);
    return new ApiError(msg || fallback, { code, kind, cause: error });
  }
  return new ApiError(fallback, { cause: error });
}
