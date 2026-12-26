import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { BreezeClient } from './api';
import { draftKey, settle, type Draft } from './drafts';

export function useDraft(client: BreezeClient, session: string, refresh: () => void, notify: (message: string) => void) {
  const key = draftKey(client.baseUrl, session);
  const [failed, setFailed] = useState(false);
  const [revision, render] = useState(0);
  const drafts = useMemo(() => new Map<string, Draft>(), [client]);
  const sending = useRef(new Set<string>());
  const get = useCallback(
    (key: string): Draft => {
      if (!drafts.has(key)) {
        try {
          drafts.set(key, JSON.parse(localStorage.getItem(key) || '{}') ?? {});
        } catch {
          drafts.set(key, {});
        }
      }
      return drafts.get(key)!;
    },
    [drafts],
  );
  const draft = get(key);
  // Typing changes the textarea alone. The rest of the app needs to know
  // when a draft appears or disappears, and when its delivery status changes.
  const text = useMemo(() => {
    const listeners = new Set<() => void>();
    return {
      get: () => get(key).text ?? '',
      subscribe(notify: () => void) {
        listeners.add(notify);
        return () => listeners.delete(notify);
      },
      changed: () => listeners.forEach((notify) => notify()),
    };
  }, [key, get]);
  const change = useCallback(
    (d: Draft) => {
      const previous = get(key);
      let saved = true;
      try {
        if (d.text || d.pending || d.files?.length || d.recovered) localStorage.setItem(key, JSON.stringify(d));
        else localStorage.removeItem(key);
        setFailed(false);
      } catch {
        setFailed(true);
        saved = false;
      }
      // Don't begin a send if a reload would lose the only way to query
      // its receipt. Keep the unsent text available to copy or try again.
      const blocked = !saved && d.pending && !previous.pending;
      drafts.set(key, blocked ? previous : d);
      if (previous.text !== d.text) text.changed();
      if (
        !!previous.text !== !!d.text ||
        !!previous.text?.trim() !== !!d.text?.trim() ||
        previous.pending !== d.pending ||
        previous.files !== d.files ||
        previous.recovered !== d.recovered
      ) {
        render((n) => n + 1);
      }
      return !blocked;
    },
    [key, drafts, get, text],
  );
  const update = useCallback((patch: Partial<Draft>) => change({ ...get(key), ...patch }), [change, get, key]);
  const begin = (text: string, files: string[]) => {
    if (get(key).pending || get(key).recovered) return;
    const id = crypto.randomUUID();
    if (!change({ pending: { id, text, files } })) {
      update({ text, files });
      notify('Message kept here. Free some browser storage before sending.');
      return;
    }
    sending.current.add(id);
    return id;
  };
  const finish = (id: string, result: 'received' | 'unsent' | 'unknown') => {
    sending.current.delete(id);
    if (get(key).pending?.id !== id) return;
    if (result === 'unknown') render((n) => n + 1);
    else change(settle(get(key), result === 'received'));
  };
  const pending = draft.pending;
  const checking = !!pending && !sending.current.has(pending.id);
  useEffect(() => {
    if (!checking || !pending) return;
    let closed = false;
    let timer: number;
    const check = async () => {
      try {
        const { status } = await client.delivery(session, pending.id);
        if (closed || get(key).pending?.id !== pending.id) return;
        change(settle(get(key), status !== 'unsent'));
        if (status === 'interrupted') notify('Delivery confirmed. The reply stopped. Check completed actions before retrying.');
        if (status === 'unsent') notify('Message was not received. Review your draft before sending.');
        refresh();
      } catch {
        if (!closed) timer = window.setTimeout(check, 3000);
      }
    };
    void check();
    return () => {
      closed = true;
      clearTimeout(timer);
    };
  }, [checking, client, session, key, get, change, refresh, notify, pending]);
  return {
    draft,
    text,
    failed,
    checking,
    begin,
    finish,
    update,
    has: (id: string) => {
      const d = get(draftKey(client.baseUrl, id));
      return !!(d.text || d.pending || d.recovered || d.files?.length);
    },
    clear: (id: string) => {
      const k = draftKey(client.baseUrl, id);
      drafts.delete(k);
      localStorage.removeItem(k);
      render(revision + 1);
    },
  };
}
