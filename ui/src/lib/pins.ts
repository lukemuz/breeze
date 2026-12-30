import { Pin, PinOff } from 'lucide-react';
import { errorMessage } from './format';
import { useWorkspace } from './workspace';

/** What is pinned, in the words of Source.is, and how to change it. */
export function usePins() {
  const w = useWorkspace();
  const pages = (w.state?.artifacts ?? []).filter((a) => a.pinned).map((a) => 'page:' + a.slug);
  const pins = [...pages, ...(w.state?.pins ?? [])];
  const toggle = (is: string) => {
    const on = !pins.includes(is);
    const done = is.startsWith('page:') ? w.client.pinArtifact(is.slice(5), on) : w.client.pinFile(is, on);
    void done.then(w.refresh, (e) => w.notify(errorMessage(e, 'Could not change this pin')));
  };
  const item = (is: string) => {
    const on = pins.includes(is);
    return { label: on ? 'Unpin' : 'Pin', icon: on ? PinOff : Pin, onSelect: () => toggle(is) };
  };
  return { pins, toggle, item };
}
