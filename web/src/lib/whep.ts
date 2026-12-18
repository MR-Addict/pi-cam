export interface WhepSession {
  pc: RTCPeerConnection;
  close: () => void;
}

export interface WhepCallbacks {
  onStream: (stream: MediaStream) => void;
  onStateChange: (state: RTCPeerConnectionState) => void;
}

function waitForIceGathering(pc: RTCPeerConnection, timeoutMs: number): Promise<void> {
  if (pc.iceGatheringState === 'complete') return Promise.resolve();
  return new Promise((resolve) => {
    let settled = false;
    const finish = () => {
      if (settled) return;
      settled = true;
      window.clearTimeout(timer);
      pc.removeEventListener('icegatheringstatechange', onChange);
      resolve();
    };
    const onChange = () => {
      if (pc.iceGatheringState === 'complete') finish();
    };
    const timer = window.setTimeout(finish, timeoutMs);
    pc.addEventListener('icegatheringstatechange', onChange);
  });
}

function normalizeLocation(location: string | null, cameraID: string): string {
  if (!location) return `/${encodeURIComponent(cameraID)}/whep`;
  try {
    const parsed = new URL(location, window.location.origin);
    return `${parsed.pathname}${parsed.search}`;
  } catch {
    return `/${encodeURIComponent(cameraID)}/whep`;
  }
}

/** Establishes a WHEP playback session through the pi-cam same-origin proxy. */
export async function startWhep(cameraID: string, callbacks: WhepCallbacks): Promise<WhepSession> {
  const pc = new RTCPeerConnection({ iceServers: [] });
  const stream = new MediaStream();

  pc.addTransceiver('video', { direction: 'recvonly' });
  pc.ontrack = (event) => {
    if (event.track.kind !== 'video') return;
    stream.addTrack(event.track);
    callbacks.onStream(stream);
  };
  pc.onconnectionstatechange = () => callbacks.onStateChange(pc.connectionState);

  let sessionLocation: string | null = null;
  const cleanup = () => {
    pc.onconnectionstatechange = null;
    try {
      if (sessionLocation) {
        void fetch(normalizeLocation(sessionLocation, cameraID), {
          method: 'DELETE',
          keepalive: true,
          credentials: 'same-origin',
        }).catch(() => undefined);
      }
    } catch {
      // Ignore teardown errors.
    }
    pc.close();
  };

  try {
    const offer = await pc.createOffer();
    await pc.setLocalDescription(offer);
    await waitForIceGathering(pc, 1500);
    const localSDP = pc.localDescription?.sdp;
    if (!localSDP) throw new Error('failed to build SDP offer');

    const response = await fetch(`/${encodeURIComponent(cameraID)}/whep`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/sdp' },
      body: localSDP,
      credentials: 'same-origin',
    });
    if (!response.ok) throw new Error(`WHEP signaling failed (${response.status})`);

    sessionLocation = response.headers.get('Location');
    const answerSDP = await response.text();
    await pc.setRemoteDescription({ type: 'answer', sdp: answerSDP });
  } catch (err) {
    cleanup();
    throw err;
  }

  let closed = false;
  return {
    pc,
    close: () => {
      if (closed) return;
      closed = true;
      cleanup();
    },
  };
}
