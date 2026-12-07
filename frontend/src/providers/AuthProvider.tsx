import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useState,
} from "react";
import { type AuthSession, fetchAuthMe, OPEN_AUTH_SESSION } from "@/api/client";
import { kratos } from "@/lib/kratos";

interface AuthContextValue extends AuthSession {
  loading: boolean;
  refresh: () => Promise<void>;
  logout: () => Promise<void>;
}

const AuthContext = createContext<AuthContextValue>({
  ...OPEN_AUTH_SESSION,
  loading: false,
  refresh: async () => {},
  logout: async () => {},
});

/**
 * Memory-only session provider (no sessionStorage / localStorage mirroring).
 * Hydrates Kratos identity + Ory Keto UI capability hints in one GET /api/auth/me call.
 */
export function AuthProvider({ children }: { children: ReactNode }) {
  const [session, setSession] = useState<AuthSession>(OPEN_AUTH_SESSION);
  const [loading, setLoading] = useState<boolean>(true);

  const refresh = useCallback(async (signal?: AbortSignal) => {
    try {
      const next = await fetchAuthMe(signal);
      if (!signal?.aborted) {
        setSession(next);
      }
    } catch {
      // Keep default open session if /api/auth/me is unreachable
    } finally {
      if (!signal?.aborted) {
        setLoading(false);
      }
    }
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    void refresh(controller.signal);
    return () => {
      controller.abort();
    };
  }, [refresh]);

  const logout = useCallback(async () => {
    try {
      const flow = await kratos.createBrowserLogoutFlow();
      if (flow.logout_token) {
        await kratos.updateLogoutFlow({ token: flow.logout_token });
      }
    } catch {
      // Best-effort logout even if session already expired
    } finally {
      setSession({
        authEnabled: true,
        authenticated: false,
        permissions: { canSwitchParticipants: false },
      });
    }
  }, []);

  return (
    <AuthContext.Provider value={{ ...session, loading, refresh, logout }}>
      {children}
    </AuthContext.Provider>
  );
}

export function useAuth(): AuthContextValue {
  return useContext(AuthContext);
}
