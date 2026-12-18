export interface CameraInfo {
  id: string;
  name: string;
  online: boolean;
  tracks: string[];
  readers: number;
  width: number;
  height: number;
  fps: number;
  bitrate: number;
}

export interface SystemStats {
  hostname: string;
  temperature_c?: number;
  load1: number;
  load5: number;
  load15: number;
  mem_total_kb: number;
  mem_available_kb: number;
  uptime_seconds: number;
}

export interface LiveMetrics {
  rttMs: number | null;
  fps: number | null;
  kbps: number | null;
}

export type StreamProtocol = 'webrtc' | 'hls';
