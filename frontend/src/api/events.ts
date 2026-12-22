import type {
  EnhancementToolProgress,
  InstallStatusUpdate,
  LaunchScanProgress,
  MagpieSessionStatus,
  MetadataQueueProgress,
  PlaySessionEndedEvent,
  RecoveredSession,
  SessionObservation,
  UpdateProgressEvent
} from "../domain/types";

export interface NativeFileDropPayload {
  x: number;
  y: number;
  paths: string[];
}

export interface SearchSourceFailure {
  source: string;
  status: string;
  message: string;
}

export interface SearchDiagnosticsEvent {
  gameId: string;
  scope: "cover" | "metadata";
  totalSources: number;
  succeededSources: number;
  failedSources: SearchSourceFailure[];
}

export interface LauncherEventMap {
  "session:observed": SessionObservation;
  "session:ended": PlaySessionEndedEvent;
  "session:scalingFailed": MagpieSessionStatus;
  "session:steamUnobserved": { gameId: string; suggestedWorkingDirectory?: string; message?: string };
  "session:recovered": RecoveredSession[];
  "session:recoveryFailed": { message: string; journalDamaged?: boolean };
  "session:snapshotWarning": { gameId: string; sessionId: string; message: string };
  "session:saveFailed": { gameId: string; sessionId: string; durationSeconds: number; error: string };
  "library:installStatusBatch": InstallStatusUpdate[];
  "metadata:progress": MetadataQueueProgress;
  "metadata:queueError": { message: string };
  "metadata:searchDiagnostics": SearchDiagnosticsEvent;
  "cover:searchDiagnostics": SearchDiagnosticsEvent;
  "backup:autoFailed": { gameId: string; message: string };
  "backup:autoSyncFailed": { gameId: string; message: string };
  "import:scanProgress": LaunchScanProgress;
  "enhancement:progress": EnhancementToolProgress;
  "window:fullscreenChanged": boolean;
  "updater:progress": UpdateProgressEvent;
  "iso:releasePending": { leaseId: string; error: string };
  "native:fileDrop": NativeFileDropPayload;
}

export type LauncherEventName = keyof LauncherEventMap;

export interface WailsRuntimeLike {
  EventsOn?: (eventName: string, callback: (...data: unknown[]) => void) => (() => void) | void;
  OnFileDrop?: (callback: (x: number, y: number, paths: string[]) => void, useDropTarget?: boolean) => void;
  OnFileDropOff?: () => void;
}

export interface LauncherEventBus {
  on<K extends LauncherEventName>(
    event: K,
    handler: (payload: LauncherEventMap[K]) => void
  ): () => void;
  onNativeFileDrop(handler: (payload: NativeFileDropPayload) => void): () => void;
}

export function createWailsEventBus(runtime?: WailsRuntimeLike): LauncherEventBus {
  const resolveRuntime = (): WailsRuntimeLike | undefined => {
    if (runtime) return runtime;
    if (typeof window !== "undefined") {
      return (window as unknown as { runtime?: WailsRuntimeLike }).runtime;
    }
    return undefined;
  };

  return {
    on(event, handler) {
      const rt = resolveRuntime();
      if (!rt?.EventsOn) return () => {};
      const unsubscribe = rt.EventsOn(event, (payload: unknown) => {
        handler(payload as LauncherEventMap[typeof event]);
      });
      return typeof unsubscribe === "function" ? unsubscribe : () => {};
    },
    onNativeFileDrop(handler) {
      const rt = resolveRuntime();
      if (rt?.OnFileDrop) {
        rt.OnFileDrop((x, y, paths) => {
          if (Array.isArray(paths) && paths.length > 0) {
            handler({ x, y, paths });
          }
        }, false);
        return () => {
          rt.OnFileDropOff?.();
        };
      }
      if (rt?.EventsOn) {
        const unsub = rt.EventsOn("native:fileDrop", (payload: unknown) => {
          const drop = payload as NativeFileDropPayload | undefined;
          if (drop && Array.isArray(drop.paths) && drop.paths.length > 0) {
            handler(drop);
          }
        });
        return typeof unsub === "function" ? unsub : () => {};
      }
      return () => {};
    }
  };
}

let activeEventBus: LauncherEventBus | null = null;

export function setLauncherEventBus(bus: LauncherEventBus): void {
  activeEventBus = bus;
}

export function resetLauncherEventBus(): void {
  activeEventBus = null;
}

export function getLauncherEventBus(): LauncherEventBus {
  if (!activeEventBus) {
    activeEventBus = createWailsEventBus();
  }
  return activeEventBus;
}
