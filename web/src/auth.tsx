import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react';
import { api } from './api';

type AuthStatus = 'loading' | 'authenticated' | 'guest';

interface AuthContextValue {
  status: AuthStatus;
  username: string | null;
  login: (username: string, password: string) => Promise<void>;
  logout: () => Promise<void>;
  invalidate: () => void;
}

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<AuthStatus>('loading');
  const [username, setUsername] = useState<string | null>(null);

  useEffect(() => {
    let active = true;
    api
      .session()
      .then((data) => {
        if (!active) return;
        setUsername(data.username);
        setStatus('authenticated');
      })
      .catch(() => {
        if (!active) return;
        setUsername(null);
        setStatus('guest');
      });
    return () => {
      active = false;
    };
  }, []);

  const login = useCallback(async (user: string, password: string) => {
    const data = await api.login(user, password);
    setUsername(data.username);
    setStatus('authenticated');
  }, []);

  const logout = useCallback(async () => {
    try {
      await api.logout();
    } catch {
      // Local state is cleared regardless of network errors.
    }
    setUsername(null);
    setStatus('guest');
  }, []);

  const invalidate = useCallback(() => {
    setUsername(null);
    setStatus('guest');
  }, []);

  const value = useMemo(
    () => ({ status, username, login, logout, invalidate }),
    [status, username, login, logout, invalidate],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
  const context = useContext(AuthContext);
  if (!context) throw new Error('useAuth must be used within AuthProvider');
  return context;
}
