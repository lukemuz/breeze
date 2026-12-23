import type { BreezeClient } from './api';
import { deviceName } from './device';

const ID = 'breeze.push_id';

export type PushState = 'unsupported' | 'blocked' | 'off' | 'on';

const supported = () => window.isSecureContext && 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window;

async function current(): Promise<PushSubscription | null> {
  const worker = await navigator.serviceWorker.getRegistration();
  return (await worker?.pushManager.getSubscription()) ?? null;
}

export async function pushState(): Promise<PushState> {
  if (!supported()) return 'unsupported';
  if (Notification.permission === 'denied') return 'blocked';
  return Notification.permission === 'granted' && (await current()) ? 'on' : 'off';
}

export const thisDevice = () => localStorage.getItem(ID) ?? '';

const register = async (client: BreezeClient, sub: PushSubscription) => {
  const { id } = await client.addPush(deviceName(), sub.toJSON());
  localStorage.setItem(ID, id);
};

/** Call this from a tap. Browsers refuse to ask otherwise. */
export async function turnOnPush(client: BreezeClient): Promise<void> {
  if ((await Notification.requestPermission()) !== 'granted')
    throw new Error('Notifications are blocked. Allow them for Breeze in your device settings.');
  const { push_key } = await client.phone();
  await navigator.serviceWorker.register('/sw.js');
  const worker = await navigator.serviceWorker.ready;
  // One made for another server's key would never arrive.
  await (await worker.pushManager.getSubscription())?.unsubscribe();
  await register(client, await worker.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: push_key }));
}

export async function turnOffPush(client: BreezeClient): Promise<void> {
  const id = thisDevice();
  if (supported()) await (await current())?.unsubscribe();
  if (id) await client.removePush(id);
  localStorage.removeItem(ID);
}

/** Browsers sometimes replace a subscription, so tell Breeze about the current one. */
export async function renewPush(client: BreezeClient): Promise<void> {
  if ((await pushState()) !== 'on' || !thisDevice()) return;
  const sub = await current();
  if (sub) await register(client, sub);
}

/** Returns where a tapped notification should lead, once. */
export async function openedPath(): Promise<string | undefined> {
  if (!('caches' in window)) return;
  const cache = await caches.open('breeze-open');
  const hit = await cache.match('/opened');
  if (!hit) return;
  await cache.delete('/opened');
  return hit.text();
}
