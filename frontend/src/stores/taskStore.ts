import { create } from "zustand";
import type { SearchDiagnosticsEvent } from "../api/events";
import type {
  EnhancementToolProgress,
  LaunchScanProgress,
  LaunchScanResult,
  MetadataQueueProgress,
  MetadataQueueSummary,
  MetadataQueueTask
} from "../domain/types";

export interface BulkScanState {
  active: boolean;
  rootPath: string;
  progress: LaunchScanProgress | null;
  result: LaunchScanResult | null;
  error: string | null;
}

export interface MetadataQueueState {
  active: boolean;
  summary: MetadataQueueSummary;
  tasksById: Record<string, MetadataQueueTask>;
  error: string | null;
}

export interface EnhancementTaskState {
  active: boolean;
  progress: EnhancementToolProgress | null;
  error: string | null;
}

export interface SearchDiagnosticsState {
  cover: Record<string, SearchDiagnosticsEvent>;
  metadata: Record<string, SearchDiagnosticsEvent>;
}

export interface TaskStoreState {
  bulkScan: BulkScanState;
  metadataQueue: MetadataQueueState;
  enhancementTool: EnhancementTaskState;
  searchDiagnostics: SearchDiagnosticsState;
  singleImportPendingGameIds: string[];

  startBulkScan: (rootPath: string) => void;
  updateBulkScanProgress: (progress: LaunchScanProgress) => void;
  finishBulkScan: (result: LaunchScanResult) => void;
  failBulkScan: (error: string) => void;
  clearBulkScan: () => void;

  setMetadataQueueSnapshot: (summary: MetadataQueueSummary, tasks?: MetadataQueueTask[]) => void;
  updateMetadataProgress: (progress: MetadataQueueProgress) => void;
  setMetadataQueueError: (error: string | null) => void;

  updateEnhancementProgress: (progress: EnhancementToolProgress) => void;
  clearEnhancementProgress: () => void;

  setSearchDiagnostics: (event: SearchDiagnosticsEvent) => void;
  clearSearchDiagnostics: (scope: "cover" | "metadata", gameId?: string) => void;

  trackSingleImportMetadata: (gameId: string) => void;
  consumeSingleImportMetadata: (gameId: string) => boolean;

  reset: () => void;
}

const emptySummary: MetadataQueueSummary = {
  total: 0,
  processed: 0,
  autoCompleted: 0,
  review: 0,
  unmatched: 0,
  failed: 0,
  remaining: 0,
  pending: 0,
  processing: 0,
  cancelled: false
};

const initialState = {
  bulkScan: {
    active: false,
    rootPath: "",
    progress: null,
    result: null,
    error: null
  } as BulkScanState,
  metadataQueue: {
    active: false,
    summary: { ...emptySummary },
    tasksById: {} as Record<string, MetadataQueueTask>,
    error: null
  } as MetadataQueueState,
  enhancementTool: {
    active: false,
    progress: null,
    error: null
  } as EnhancementTaskState,
  searchDiagnostics: {
    cover: {} as Record<string, SearchDiagnosticsEvent>,
    metadata: {} as Record<string, SearchDiagnosticsEvent>
  } as SearchDiagnosticsState,
  singleImportPendingGameIds: [] as string[]
};

function isQueueActive(summary: MetadataQueueSummary): boolean {
  const processing = summary.processing ?? 0;
  if (summary.cancelled) {
    return processing > 0;
  }
  return processing > 0 || (summary.pending ?? 0) > 0;
}

export const useTaskStore = create<TaskStoreState>((set, get) => ({
  ...initialState,

  startBulkScan(rootPath) {
    set({
      bulkScan: {
        active: true,
        rootPath,
        progress: null,
        result: null,
        error: null
      }
    });
  },

  updateBulkScanProgress(progress) {
    set((state) => ({
      bulkScan: {
        ...state.bulkScan,
        progress
      }
    }));
  },

  finishBulkScan(result) {
    set((state) => ({
      bulkScan: {
        ...state.bulkScan,
        active: false,
        result,
        error: null
      }
    }));
  },

  failBulkScan(error) {
    set((state) => ({
      bulkScan: {
        ...state.bulkScan,
        active: false,
        error
      }
    }));
  },

  clearBulkScan() {
    set({ bulkScan: { ...initialState.bulkScan } });
  },

  setMetadataQueueSnapshot(summary, tasks = []) {
    const tasksById: Record<string, MetadataQueueTask> = {};
    for (const task of tasks) {
      if (task?.id) tasksById[task.id] = task;
    }
    set({
      metadataQueue: {
        active: isQueueActive(summary),
        summary,
        tasksById,
        error: null
      }
    });
  },

  updateMetadataProgress(progress) {
    set((state) => {
      const nextTasks = { ...state.metadataQueue.tasksById };
      if (progress.task?.id) {
        nextTasks[progress.task.id] = progress.task;
      }
      const { task: _ignored, game: _ignoredGame, ...summary } = progress;
      return {
        metadataQueue: {
          active: isQueueActive(summary),
          summary,
          tasksById: nextTasks,
          error: null
        }
      };
    });
  },

  setMetadataQueueError(error) {
    set((state) => ({
      metadataQueue: {
        ...state.metadataQueue,
        error
      }
    }));
  },

  updateEnhancementProgress(progress) {
    const terminal =
      progress.phase === "available" ||
      progress.phase === "failed" ||
      progress.phase === "cancelled";
    set({
      enhancementTool: {
        active: !terminal,
        progress,
        error: progress.phase === "failed" ? progress.error || "工具处理失败" : null
      }
    });
  },

  clearEnhancementProgress() {
    set({ enhancementTool: { ...initialState.enhancementTool } });
  },

  setSearchDiagnostics(event) {
    if (!event?.gameId || (event.scope !== "cover" && event.scope !== "metadata")) return;
    set((state) => ({
      searchDiagnostics: {
        ...state.searchDiagnostics,
        [event.scope]: {
          ...state.searchDiagnostics[event.scope],
          [event.gameId]: event
        }
      }
    }));
  },

  clearSearchDiagnostics(scope, gameId) {
    set((state) => {
      if (!gameId) {
        return {
          searchDiagnostics: {
            ...state.searchDiagnostics,
            [scope]: {}
          }
        };
      }
      const nextScope = { ...state.searchDiagnostics[scope] };
      delete nextScope[gameId];
      return {
        searchDiagnostics: {
          ...state.searchDiagnostics,
          [scope]: nextScope
        }
      };
    });
  },

  trackSingleImportMetadata(gameId) {
    if (!gameId) return;
    set((state) =>
      state.singleImportPendingGameIds.includes(gameId)
        ? state
        : { singleImportPendingGameIds: [...state.singleImportPendingGameIds, gameId] }
    );
  },

  consumeSingleImportMetadata(gameId) {
    if (!gameId || !get().singleImportPendingGameIds.includes(gameId)) return false;
    set((state) => ({
      singleImportPendingGameIds: state.singleImportPendingGameIds.filter((id) => id !== gameId)
    }));
    return true;
  },

  reset() {
    set({
      bulkScan: { ...initialState.bulkScan },
      metadataQueue: {
        active: false,
        summary: { ...emptySummary },
        tasksById: {},
        error: null
      },
      enhancementTool: { ...initialState.enhancementTool },
      searchDiagnostics: {
        cover: {},
        metadata: {}
      },
      singleImportPendingGameIds: []
    });
  }
}));
