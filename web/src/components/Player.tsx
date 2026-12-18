import { useCallback, useEffect, useRef, useState } from 'react';
import type HlsType from 'hls.js';
import type { CameraInfo, LiveMetrics, StreamProtocol } from '../types';
import { startWhep, type WhepSession } from '../lib/whep';

type StreamStatus = 'connecting' | 'live' | 'offline' | 'error';

interface PlayerProps {
  camera: CameraInfo;
  onMetrics: (metrics: LiveMetrics | null) => void;
  onProtocolChange: (protocol: StreamProtocol) => void;
}

export default function Player({ camera, onMetrics, onProtocolChange }: PlayerProps) {
  const videoRef = useRef<HTMLVideoElement>(null);
  const stageRef = useRef<HTMLDivElement>(null);
  const [protocol, setProtocol] = useState<StreamProtocol>('webrtc');
  const [status, setStatus] = useState<StreamStatus>('connecting');
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    onProtocolChange(protocol);
  }, [protocol, onProtocolChange]);

  useEffect(() => {
    const video = videoRef.current;
    if (!video) return;

    onMetrics(null);
    if (!camera.online) {
      setStatus('offline');
      video.srcObject = null;
      video.removeAttribute('src');
      video.load();
      return;
    }

    let cancelled = false;
    let failed = false;
    let session: WhepSession | null = null;
    let hls: HlsType | null = null;
    let retryTimer: number | undefined;
    let connectTimer: number | undefined;
    let statsTimer: number | undefined;
    const nativeListeners: Array<[string, () => void]> = [];

    setStatus('connecting');

    const fail = (reason: string) => {
      if (cancelled || failed) return;
      failed = true;
      console.warn(`[pi-cam] ${protocol} playback failed: ${reason}`);
      if (protocol === 'webrtc') {
        setProtocol('hls');
        return;
      }
      setStatus('error');
      retryTimer = window.setTimeout(() => setAttempt((n) => n + 1), 3000);
    };

    if (protocol === 'webrtc') {
      startWhep(camera.id, {
        onStream: (stream) => {
          if (cancelled) return;
          video.srcObject = stream;
          void video.play().catch(() => undefined);
        },
        onStateChange: (state) => {
          if (cancelled || failed) return;
          if (state === 'connected') {
            setStatus('live');
            if (connectTimer !== undefined) {
              window.clearTimeout(connectTimer);
              connectTimer = undefined;
            }
          } else if (state === 'failed' || state === 'closed') {
            fail(`connection ${state}`);
          }
        },
      })
        .then((started) => {
          if (cancelled) {
            started.close();
            return;
          }
          session = started;
          if (started.pc.connectionState === 'connected') {
            setStatus('live');
            return;
          }
          connectTimer = window.setTimeout(() => {
            if (!cancelled && started.pc.connectionState !== 'connected') {
              fail('connection timeout');
            }
          }, 8000);
        })
        .catch((err: unknown) => {
          fail(err instanceof Error ? err.message : String(err));
        });

      let prevBytes = 0;
      let prevTs = 0;
      statsTimer = window.setInterval(() => {
        const pc = session?.pc;
        if (!pc) return;
        void pc
          .getStats()
          .then((report) => {
            if (cancelled) return;
            let rttMs: number | null = null;
            let fps: number | null = null;
            let bytes: number | null = null;
            let ts: number | null = null;
            report.forEach((entry) => {
              const stat = entry as unknown as Record<string, unknown>;
              if (
                entry.type === 'candidate-pair' &&
                stat.state === 'succeeded' &&
                stat.nominated === true &&
                typeof stat.currentRoundTripTime === 'number'
              ) {
                rttMs = Math.max(1, Math.round(stat.currentRoundTripTime * 1000));
              }
              if (entry.type === 'inbound-rtp' && stat.kind === 'video') {
                if (typeof stat.framesPerSecond === 'number') {
                  fps = Math.round(stat.framesPerSecond);
                }
                if (typeof stat.bytesReceived === 'number') {
                  bytes = stat.bytesReceived;
                }
                if (typeof entry.timestamp === 'number') {
                  ts = entry.timestamp;
                }
              }
            });
            let kbps: number | null = null;
            if (bytes !== null && ts !== null && prevBytes > 0 && ts > prevTs) {
              kbps = Math.round(((bytes - prevBytes) * 8) / (ts - prevTs));
            }
            if (bytes !== null && ts !== null) {
              prevBytes = bytes;
              prevTs = ts;
            }
            onMetrics({ rttMs, fps, kbps });
          })
          .catch(() => undefined);
      }, 2000);
    } else {
      const source = `/${encodeURIComponent(camera.id)}/index.m3u8`;
      // hls.js is loaded on demand so the WebRTC path ships a much smaller bundle.
      // It is preferred everywhere MSE is available; native HLS is only a Safari/iOS fallback.
      void import('hls.js')
        .then(({ default: Hls }) => {
          if (cancelled) return;
          if (Hls.isSupported()) {
            const instance = new Hls({ lowLatencyMode: true, backBufferLength: 30 });
            hls = instance;
            instance.loadSource(source);
            instance.attachMedia(video);
            instance.on(Hls.Events.MANIFEST_PARSED, () => {
              if (cancelled) return;
              setStatus('live');
              void video.play().catch(() => undefined);
            });
            instance.on(Hls.Events.ERROR, (_event, data) => {
              if (!data.fatal) return;
              fail(`hls ${data.type}`);
            });
            return;
          }
          if (video.canPlayType('application/vnd.apple.mpegurl')) {
            const onReady = () => {
              if (cancelled) return;
              setStatus('live');
              void video.play().catch(() => undefined);
            };
            const onError = () => fail('native hls error');
            nativeListeners.push(['loadedmetadata', onReady], ['error', onError]);
            for (const [event, listener] of nativeListeners) {
              video.addEventListener(event, listener);
            }
            video.src = source;
            return;
          }
          fail('hls unsupported');
        })
        .catch(() => fail('hls chunk load failed'));
    }

    return () => {
      cancelled = true;
      if (retryTimer !== undefined) window.clearTimeout(retryTimer);
      if (connectTimer !== undefined) window.clearTimeout(connectTimer);
      if (statsTimer !== undefined) window.clearInterval(statsTimer);
      session?.close();
      hls?.destroy();
      for (const [event, listener] of nativeListeners) {
        video.removeEventListener(event, listener);
      }
      video.srcObject = null;
      video.removeAttribute('src');
      video.load();
    };
  }, [camera.id, camera.online, protocol, attempt, onMetrics]);

  const reconnect = useCallback(() => {
    setProtocol('webrtc');
    setAttempt((n) => n + 1);
  }, []);

  const toggleProtocol = useCallback(() => {
    setProtocol((current) => (current === 'webrtc' ? 'hls' : 'webrtc'));
    setAttempt((n) => n + 1);
  }, []);

  const enterFullscreen = useCallback(() => {
    const stage = stageRef.current;
    if (!stage) return;
    if (document.fullscreenElement) {
      void document.exitFullscreen();
    } else {
      void stage.requestFullscreen().catch(() => undefined);
    }
  }, []);

  const statusLabel =
    status === 'live'
      ? 'LIVE'
      : status === 'connecting'
        ? '连接中'
        : status === 'offline'
          ? '离线'
          : '重试中';

  return (
    <div className={`stage ${status === 'live' ? 'is-live' : ''}`} ref={stageRef}>
      <video ref={videoRef} className="stage-video" playsInline muted autoPlay />
      <div className="stage-top">
        <span className={`live-badge ${status === 'live' ? 'is-on' : ''}`}>
          <span className="live-dot" aria-hidden="true" />
          {statusLabel}
        </span>
        <span className="chip">{protocol === 'webrtc' ? 'WebRTC 低延迟' : 'HLS 兼容模式'}</span>
      </div>

      {status !== 'live' && (
        <div className="stage-overlay" role="status">
          {status === 'connecting' && (
            <>
              <span className="spinner" aria-hidden="true" />
              <p>正在建立 {protocol === 'webrtc' ? 'WebRTC' : 'HLS'} 连接…</p>
            </>
          )}
          {status === 'offline' && (
            <>
              <p className="overlay-title">摄像头离线</p>
              <p className="overlay-sub">等待设备恢复画面…</p>
            </>
          )}
          {status === 'error' && (
            <>
              <p className="overlay-title">画面暂时不可用</p>
              <p className="overlay-sub">3 秒后自动重试</p>
            </>
          )}
        </div>
      )}

      <div className="stage-controls">
        <span className="control-hint">
          {protocol === 'webrtc' ? '端到端硬件编码 · WebRTC 直连' : '兼容模式 · 延迟略高'}
        </span>
        <div className="stage-buttons">
          <button className="control-button" type="button" onClick={toggleProtocol}>
            {protocol === 'webrtc' ? '切换 HLS' : '切换 WebRTC'}
          </button>
          <button className="control-button" type="button" onClick={reconnect}>
            重连
          </button>
          <button className="control-button" type="button" onClick={enterFullscreen}>
            全屏
          </button>
        </div>
      </div>
    </div>
  );
}
