import { useCallback, useEffect, useRef, useState } from "react";
import { EventsOn } from "../../wailsjs/runtime/runtime";
import { errorText } from "./api";

export type EventName = "progress" | "log" | "extraction" | "validation" | "browserStatus" | "leads";

/** Assina um evento do backend enquanto o componente existir. */
export function useEvent<T>(name: EventName, handler: (data: T) => void) {
  const ref = useRef(handler);
  ref.current = handler;
  useEffect(() => EventsOn(name, (data: T) => ref.current(data)), [name]);
}

export type Loaded<T> = { data?: T; error?: string; loading: boolean; reload: () => void };

/** Carrega dados e ignora respostas que chegarem fora de ordem. */
export function useLoad<T>(load: () => Promise<T>, deps: unknown[]): Loaded<T> {
  const [state, setState] = useState<{ data?: T; error?: string; loading: boolean }>({ loading: true });
  const seq = useRef(0);
  const fn = useRef(load);
  fn.current = load;
  const reload = useCallback(() => {
    const id = ++seq.current;
    setState((s) => ({ ...s, loading: true }));
    fn.current().then(
      (data) => id === seq.current && setState({ data, loading: false }),
      (e) => id === seq.current && setState((s) => ({ ...s, error: errorText(e), loading: false })),
    );
  }, []);
  useEffect(() => {
    reload();
    return () => void seq.current++;
  }, deps); // eslint-disable-line react-hooks/exhaustive-deps
  return { ...state, reload };
}

/** Limita a frequência de fn, garantindo uma execução ao final da rajada. */
export function useThrottled(fn: () => void, ms: number): () => void {
  const ref = useRef(fn);
  ref.current = fn;
  const timer = useRef(0);
  useEffect(() => () => window.clearTimeout(timer.current), []);
  return useCallback(() => {
    if (timer.current) return;
    timer.current = window.setTimeout(() => {
      timer.current = 0;
      ref.current();
    }, ms);
  }, [ms]);
}

export function useDebounced<T>(value: T, ms: number): T {
  const [v, setV] = useState(value);
  useEffect(() => {
    const t = window.setTimeout(() => setV(value), ms);
    return () => window.clearTimeout(t);
  }, [value, ms]);
  return v;
}
