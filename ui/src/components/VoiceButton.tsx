import { useCallback, useEffect, useRef, useState } from 'react';
import { Loader2, Mic, Square } from 'lucide-react';
import { errorMessage } from '../lib/format';
import { useWorkspace } from '../lib/workspace';

type BrowserRecognition = {
  continuous: boolean;
  interimResults: boolean;
  lang: string;
  onresult: ((ev: { results: ArrayLike<{ isFinal?: boolean; 0: { transcript: string } }> }) => void) | null;
  onerror: ((ev: { error?: string }) => void) | null;
  onend: (() => void) | null;
  start: () => void;
  stop: () => void;
};

function browserSpeechCtor(): (new () => BrowserRecognition) | null {
  const w = window as unknown as {
    SpeechRecognition?: new () => BrowserRecognition;
    webkitSpeechRecognition?: new () => BrowserRecognition;
  };
  return w.SpeechRecognition || w.webkitSpeechRecognition || null;
}

export function VoiceButton({
  disabled,
  onTranscript,
}: {
  disabled: boolean;
  onTranscript: (text: string, autoSend: boolean) => void;
}) {
  const w = useWorkspace();
  const voice = w.state?.settings.voice;
  const serverSTT = !!voice?.stt_base_url;
  const [recording, setRecording] = useState(false);
  const [transcribing, setTranscribing] = useState(false);

  const recorderRef = useRef<MediaRecorder | null>(null);
  const streamRef = useRef<MediaStream | null>(null);
  const chunksRef = useRef<Blob[]>([]);
  const speechRef = useRef<BrowserRecognition | null>(null);
  const transcriptRef = useRef('');

  const cleanupMedia = useCallback(() => {
    streamRef.current?.getTracks().forEach((t) => t.stop());
    streamRef.current = null;
    recorderRef.current = null;
  }, []);

  const stop = useCallback(() => {
    if (recorderRef.current && recorderRef.current.state !== 'inactive') {
      recorderRef.current.stop();
    }
    if (speechRef.current) {
      try {
        speechRef.current.stop();
      } catch {
        // ignore if already ended
      }
    }
    setRecording(false);
  }, []);

  const start = useCallback(async () => {
    if (disabled || transcribing) return;
    const autoSend = !!voice?.auto_send;

    if (serverSTT) {
      if (!navigator.mediaDevices?.getUserMedia || typeof MediaRecorder === 'undefined') {
        w.notify('Microphone recording is unavailable in this browser.');
        return;
      }
      try {
        const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
        streamRef.current = stream;
        chunksRef.current = [];
        const mime = MediaRecorder.isTypeSupported('audio/webm;codecs=opus')
          ? 'audio/webm;codecs=opus'
          : MediaRecorder.isTypeSupported('audio/webm')
            ? 'audio/webm'
            : '';
        const recorder = mime ? new MediaRecorder(stream, { mimeType: mime }) : new MediaRecorder(stream);
        recorderRef.current = recorder;
        recorder.ondataavailable = (ev) => {
          if (ev.data.size > 0) chunksRef.current.push(ev.data);
        };
        recorder.onstop = async () => {
          const blob = new Blob(chunksRef.current, { type: recorder.mimeType || 'audio/webm' });
          cleanupMedia();
          if (blob.size === 0) return;
          setTranscribing(true);
          try {
            const ext = blob.type.includes('mp4') ? 'm4a' : blob.type.includes('ogg') ? 'ogg' : 'webm';
            const res = await w.client.transcribeAudio(blob, `voice.${ext}`);
            if (res.text.trim()) onTranscript(res.text.trim(), autoSend);
            else w.notify('No speech detected.');
          } catch (err) {
            w.notify(errorMessage(err, 'Transcription failed'));
          } finally {
            setTranscribing(false);
          }
        };
        recorder.start();
        setRecording(true);
      } catch (err) {
        cleanupMedia();
        w.notify(errorMessage(err, 'Microphone access denied'));
      }
      return;
    }

    const Ctor = browserSpeechCtor();
    if (!Ctor) {
      w.notify('Set up a local Whisper endpoint in Settings → Voice for speech-to-text.');
      return;
    }
    try {
      const rec = new Ctor();
      rec.continuous = true;
      rec.interimResults = false;
      rec.lang = navigator.language || 'en-US';
      transcriptRef.current = '';
      rec.onresult = (ev) => {
        const parts: string[] = [];
        for (let i = 0; i < ev.results.length; i++) {
          const t = ev.results[i]?.[0]?.transcript?.trim();
          if (t) parts.push(t);
        }
        transcriptRef.current = parts.join(' ');
      };
      rec.onerror = (ev) => {
        if (ev.error && ev.error !== 'no-speech' && ev.error !== 'aborted') {
          w.notify(`Voice error: ${ev.error}`);
        }
        setRecording(false);
        speechRef.current = null;
      };
      rec.onend = () => {
        setRecording(false);
        speechRef.current = null;
        const text = transcriptRef.current.trim();
        transcriptRef.current = '';
        if (text) onTranscript(text, autoSend);
      };
      speechRef.current = rec;
      rec.start();
      setRecording(true);
    } catch (err) {
      w.notify(errorMessage(err, 'Could not start voice input'));
    }
  }, [cleanupMedia, disabled, onTranscript, serverSTT, transcribing, voice?.auto_send, w]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.altKey && !e.ctrlKey && !e.metaKey && e.key.toLowerCase() === 'v') {
        e.preventDefault();
        if (recording) stop();
        else void start();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [recording, start, stop]);

  useEffect(
    () => () => {
      cleanupMedia();
      try {
        speechRef.current?.stop();
      } catch {
        // ignore
      }
    },
    [cleanupMedia],
  );

  if (transcribing) {
    return (
      <button
        type="button"
        disabled
        aria-label="Transcribing audio"
        title="Transcribing…"
        className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl text-amber-300"
      >
        <Loader2 className="h-4 w-4 animate-spin" />
      </button>
    );
  }
  return (
    <button
      type="button"
      disabled={disabled}
      onClick={() => (recording ? stop() : void start())}
      aria-label={recording ? 'Stop voice recording' : 'Voice input (Alt+V)'}
      title={recording ? 'Stop recording (Alt+V)' : 'Voice input (Alt+V)'}
      className={
        'flex h-9 w-9 shrink-0 items-center justify-center rounded-xl transition ' +
        (recording
          ? 'animate-pulse bg-rose-500/20 text-rose-300 ring-1 ring-rose-500/40 hover:bg-rose-500/30'
          : 'text-zinc-400 hover:bg-white/5 hover:text-zinc-100 disabled:opacity-40')
      }
    >
      {recording ? <Square className="h-3.5 w-3.5 fill-current" /> : <Mic className="h-4 w-4" />}
    </button>
  );
}
