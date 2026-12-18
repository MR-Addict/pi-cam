import { useCallback, useEffect, useState } from 'react';
import { api, ApiError } from '../api';
import { useAuth } from '../auth';
import Player from '../components/Player';
import StatCard, { type StatItem } from '../components/StatCard';
import type { CameraInfo, LiveMetrics, StreamProtocol, SystemStats } from '../types';

function formatUptime(seconds: number): string {
  const total = Math.max(0, Math.floor(seconds));
  const days = Math.floor(total / 86400);
  const hours = Math.floor((total % 86400) / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  if (days > 0) return `${days} 天 ${hours} 小时`;
  if (hours > 0) return `${hours} 小时 ${minutes} 分`;
  return `${minutes} 分钟`;
}

export default function LivePage() {
  const { invalidate } = useAuth();
  const [cameras, setCameras] = useState<CameraInfo[] | null>(null);
  const [system, setSystem] = useState<SystemStats | null>(null);
  const [metrics, setMetrics] = useState<LiveMetrics | null>(null);
  const [protocol, setProtocol] = useState<StreamProtocol>('webrtc');
  const [loadError, setLoadError] = useState<string | null>(null);

  useEffect(() => {
    let active = true;
    const load = async () => {
      try {
        const [cameraData, systemData] = await Promise.all([api.cameras(), api.system()]);
        if (!active) return;
        setCameras(cameraData.cameras);
        setSystem(systemData);
        setLoadError(null);
      } catch (err) {
        if (!active) return;
        if (err instanceof ApiError && err.status === 401) {
          invalidate();
          return;
        }
        setLoadError('无法获取状态数据，正在重试…');
      }
    };
    void load();
    const timer = window.setInterval(() => {
      void load();
    }, 3000);
    return () => {
      active = false;
      window.clearInterval(timer);
    };
  }, [invalidate]);

  const handleMetrics = useCallback((next: LiveMetrics | null) => setMetrics(next), []);
  const handleProtocol = useCallback((next: StreamProtocol) => setProtocol(next), []);

  const camera = cameras?.[0] ?? null;
  const protocolLabel =
    protocol === 'webrtc'
      ? metrics?.rttMs != null
        ? `WebRTC · 往返 ${metrics.rttMs} ms`
        : 'WebRTC'
      : 'HLS 兼容模式';

  const pictureItems: StatItem[] = camera
    ? [
        { label: '分辨率', value: `${camera.width} × ${camera.height}` },
        {
          label: '帧率',
          value: metrics?.fps != null ? `${metrics.fps} fps` : `${camera.fps} fps`,
        },
        {
          label: '码率',
          value:
            metrics?.kbps != null
              ? `${(metrics.kbps / 1000).toFixed(2)} Mbps`
              : `${(camera.bitrate / 1_000_000).toFixed(1)} Mbps`,
        },
        { label: '传输', value: protocolLabel },
      ]
    : [];

  const streamItems: StatItem[] = camera
    ? [
        { label: '状态', value: camera.online ? '在线' : '离线' },
        { label: '观看人数', value: String(camera.readers) },
        { label: '编码', value: camera.tracks.length > 0 ? camera.tracks.join(' / ') : 'H.264' },
        {
          label: 'RTSP 地址',
          value: `rtsp://${window.location.hostname}:8554/${camera.id}`,
          mono: true,
        },
      ]
    : [];

  const memoryPercent =
    system && system.mem_total_kb > 0
      ? `${Math.round((1 - system.mem_available_kb / system.mem_total_kb) * 100)}%`
      : '—';

  const deviceItems: StatItem[] = [
    { label: '主机', value: system?.hostname ?? '—' },
    {
      label: '温度',
      value: system?.temperature_c != null ? `${system.temperature_c.toFixed(1)} °C` : '—',
    },
    { label: '负载', value: system ? system.load1.toFixed(2) : '—' },
    { label: '内存占用', value: memoryPercent },
    { label: '运行时间', value: system ? formatUptime(system.uptime_seconds) : '—' },
  ];

  return (
    <div className="live-page">
      <div className="page-head">
        <div>
          <p className="eyebrow">实时监控</p>
          <h1>{camera?.name ?? '监控画面'}</h1>
        </div>
        {camera && (
          <span className={`status-pill ${camera.online ? 'is-online' : 'is-offline'}`}>
            <span className="status-dot" aria-hidden="true" />
            {camera.online ? '摄像头在线' : '摄像头离线'}
          </span>
        )}
      </div>

      {loadError && (
        <p className="banner" role="status">
          {loadError}
        </p>
      )}

      {cameras === null ? (
        <div className="stage stage--placeholder">
          <span className="spinner" aria-hidden="true" />
        </div>
      ) : camera === null ? (
        <div className="card empty-card">尚未配置摄像头</div>
      ) : (
        <>
          <Player
            key={camera.id}
            camera={camera}
            onMetrics={handleMetrics}
            onProtocolChange={handleProtocol}
          />
          <div className="stats-grid">
            <StatCard title="画面" items={pictureItems} />
            <StatCard title="流状态" items={streamItems} />
            <StatCard title="设备" items={deviceItems} />
          </div>
        </>
      )}
    </div>
  );
}
