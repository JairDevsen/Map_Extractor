import { afterEach, vi } from "vitest";
import { cleanup } from "@testing-library/react";

// O jsdom não implementa estas APIs do navegador.
HTMLDialogElement.prototype.showModal = function () {
  this.open = true;
};
window.matchMedia = ((query: string) => ({ matches: false, media: query, addEventListener() {}, removeEventListener() {} })) as never;
window.ResizeObserver = class {
  observe() {}
  unobserve() {}
  disconnect() {}
};
// Imita o runtime do Wails: assinaturas de eventos e área de transferência.
const listeners = new Map<string, Set<(data: unknown) => void>>();
export const emit = (event: string, data?: unknown) => listeners.get(event)?.forEach((fn) => fn(data));
vi.mock("../../wailsjs/runtime/runtime", () => ({
  EventsOn: (name: string, fn: (data: unknown) => void) => {
    if (!listeners.has(name)) listeners.set(name, new Set());
    listeners.get(name)!.add(fn);
    return () => listeners.get(name)!.delete(fn);
  },
  ClipboardSetText: async () => true,
}));

afterEach(() => {
  cleanup();
  localStorage.clear();
});
