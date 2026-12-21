import { create } from "zustand";
import type {
  MonitoringState,
  PlaySessionEndedEvent,
  RecoveredSession,
  SessionObservation
} from "../domain/types";

export interface ActiveSessionState {
  gameId: string;
  sessionId: string;
  startedAt: string;
  observedSeconds: number;
  observedAt: string;
  monitoringState: MonitoringState;
  reason?: string;
}

export interface SessionSaveFailure {
  gameId: string;
  sessionId: string;
  durationSeconds: number;
  error: string;
}

export interface SessionStoreState {
  activeSessions: Record<string, ActiveSessionState>;
  recoveredNotices: RecoveredSession[];
  sessionSaveFailures: Record<string, SessionSaveFailure>;
  launchingGameId: string | null;

  setLaunchingGameId: (gameId: string | null) => void;
  startSession: (payload: {
    gameId: string;
    sessionId: string;
    startedAt: string;
    tracked?: boolean;
  }) => void;
  applyObservation: (event: SessionObservation) => void;
  endSession: (event: PlaySessionEndedEvent) => void;
  setRecoveredNotices: (sessions: RecoveredSession[]) => void;
  dismissRecoveredNotices: () => void;
  recordSaveFailure: (failure: SessionSaveFailure) => void;
  clearSaveFailure: (sessionId: string) => void;
  reset: () => void;
}

const initialState = {
  activeSessions: {} as Record<string, ActiveSessionState>,
  recoveredNotices: [] as RecoveredSession[],
  sessionSaveFailures: {} as Record<string, SessionSaveFailure>,
  launchingGameId: null as string | null
};

export const useSessionStore = create<SessionStoreState>((set) => ({
  ...initialState,

  setLaunchingGameId(launchingGameId) {
    set({ launchingGameId });
  },

  startSession({ gameId, sessionId, startedAt, tracked = true }) {
    if (!gameId || !sessionId) return;
    set((state) => ({
      launchingGameId: state.launchingGameId === gameId ? null : state.launchingGameId,
      activeSessions: {
        ...state.activeSessions,
        [gameId]: {
          gameId,
          sessionId,
          startedAt,
          observedSeconds: 0,
          observedAt: startedAt,
          monitoringState: tracked ? "running" : "untracked"
        }
      }
    }));
  },

  applyObservation(event) {
    if (!event?.gameId || !event.sessionId) return;
    set((state) => {
      const existing = state.activeSessions[event.gameId];
      return {
        activeSessions: {
          ...state.activeSessions,
          [event.gameId]: {
            gameId: event.gameId,
            sessionId: event.sessionId,
            startedAt: existing?.startedAt || event.observedAt,
            observedSeconds: Math.max(0, Number(event.seconds) || 0),
            observedAt: event.observedAt,
            monitoringState: event.state,
            reason: event.reason
          }
        }
      };
    });
  },

  endSession(event) {
    if (!event?.gameId) return;
    set((state) => {
      const next = { ...state.activeSessions };
      delete next[event.gameId];
      return { activeSessions: next };
    });
  },

  setRecoveredNotices(sessions) {
    set({ recoveredNotices: Array.isArray(sessions) ? sessions : [] });
  },

  dismissRecoveredNotices() {
    set({ recoveredNotices: [] });
  },

  recordSaveFailure(failure) {
    if (!failure?.sessionId) return;
    set((state) => ({
      sessionSaveFailures: {
        ...state.sessionSaveFailures,
        [failure.sessionId]: failure
      }
    }));
  },

  clearSaveFailure(sessionId) {
    set((state) => {
      const next = { ...state.sessionSaveFailures };
      delete next[sessionId];
      return { sessionSaveFailures: next };
    });
  },

  reset() {
    set({ ...initialState });
  }
}));
