import type { CameraInfo, SystemStats } from './types';

export class ApiError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  let response: Response;
  try {
    response = await fetch(url, { credentials: 'same-origin', ...init });
  } catch {
    throw new ApiError(0, '无法连接到服务器');
  }
  if (!response.ok) {
    let message = `请求失败 (${response.status})`;
    try {
      const data: unknown = await response.json();
      if (
        typeof data === 'object' &&
        data !== null &&
        'error' in data &&
        typeof (data as { error: unknown }).error === 'string'
      ) {
        message = (data as { error: string }).error;
      }
    } catch {
      // Response was not JSON; keep the generic message.
    }
    throw new ApiError(response.status, message);
  }
  return (await response.json()) as T;
}

function jsonRequest(method: string, body: unknown): RequestInit {
  return {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  };
}

export const api = {
  session: () => request<{ username: string }>('/api/session'),
  login: (username: string, password: string) =>
    request<{ username: string }>('/api/login', jsonRequest('POST', { username, password })),
  logout: () => request<{ status: string }>('/api/logout', { method: 'POST' }),
  cameras: () => request<{ cameras: CameraInfo[] }>('/api/cameras'),
  system: () => request<SystemStats>('/api/system'),
};
