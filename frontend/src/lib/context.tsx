import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { CircleAlert, CircleCheck, X } from "lucide-react";
import { api, errorText, type app, type config, type domain, type worker } from "./api";
import { useEvent } from "./hooks";
import { emptyFilter } from "./labels";
import { emptyDraft, type Draft } from "./draft";

export type Page = "painel" | "nova" | "extracoes" | "leads" | "validador" | "historico" | "configuracoes";

type Toast = { id: number; text: string; bad: boolean };

type Ctx = {
  boot: app.Bootstrap;
  settings: config.Settings;
  setSettings: (s: config.Settings) => void;
  niches: domain.Niche[];
  sets: domain.NicheSet[];
  reloadNiches: () => Promise<void>;
  progress: worker.Progress;
  page: Page;
  go: (p: Page) => void;
  /** Extração aberta na página Extrações. */
  openExtraction: number;
  showExtraction: (id: number) => void;
  filter: domain.LeadFilter;
  setFilter: (f: Partial<domain.LeadFilter>) => void;
  showLeads: (f: Partial<domain.LeadFilter>) => void;
  draft: Draft;
  setDraft: (d: Partial<Draft>) => void;
  toast: (text: string, bad?: boolean) => void;
  /** Executa uma ação e mostra o erro, se houver. Devolve se deu certo. */
  run: (action: () => Promise<unknown>, success?: string) => Promise<boolean>;
};

const AppContext = createContext<Ctx | null>(null);

export function useApp(): Ctx {
  const v = useContext(AppContext);
  if (!v) throw new Error("useApp fora do AppProvider");
  return v;
}

const DRAFT_KEY = "rascunho";

function storedDraft(base: Draft): Draft {
  try {
    return { ...base, ...JSON.parse(localStorage.getItem(DRAFT_KEY) ?? "{}") };
  } catch {
    return base; // rascunho corrompido: começa do zero
  }
}

export function AppProvider({ boot, children }: { boot: app.Bootstrap; children: ReactNode }) {
  const [settings, setSettings] = useState(boot.settings);
  const [niches, setNiches] = useState(boot.niches);
  const [sets, setSets] = useState(boot.nicheSets);
  const [progress, setProgress] = useState(boot.progress);
  const [page, go] = useState<Page>("painel");
  const [openExtraction, setOpen] = useState(0);
  const [filter, patchFilter] = useState<domain.LeadFilter>({ ...emptyFilter, pageSize: boot.settings.pageSize });
  const [draft, patchDraft] = useState(() => storedDraft(emptyDraft(boot.settings)));
  const [toasts, setToasts] = useState<Toast[]>([]);
  const nextId = useRef(1);

  useEvent<worker.Progress>("progress", setProgress);

  useEffect(() => {
    const media = matchMedia("(prefers-color-scheme: light)");
    const apply = () => {
      const t = settings.theme === "sistema" ? (media.matches ? "claro" : "escuro") : settings.theme;
      document.documentElement.dataset.theme = t;
    };
    apply();
    media.addEventListener("change", apply);
    return () => media.removeEventListener("change", apply);
  }, [settings.theme]);

  useEffect(() => localStorage.setItem(DRAFT_KEY, JSON.stringify(draft)), [draft]);

  const dismiss = useCallback((id: number) => setToasts((t) => t.filter((x) => x.id !== id)), []);
  const toast = useCallback(
    (text: string, bad = false) => {
      const id = nextId.current++;
      setToasts((t) => [...t.slice(-3), { id, text, bad }]);
      window.setTimeout(() => dismiss(id), bad ? 9000 : 4500);
    },
    [dismiss],
  );
  const run = useCallback(
    async (action: () => Promise<unknown>, success?: string) => {
      try {
        await action();
        if (success) toast(success);
        return true;
      } catch (e) {
        toast(errorText(e), true);
        return false;
      }
    },
    [toast],
  );
  const reloadNiches = useCallback(async () => {
    const [n, s] = await Promise.all([api.Niches(), api.NicheSets()]);
    setNiches(n);
    setSets(s);
  }, []);
  // Mudar qualquer filtro volta à primeira página; mudar só a página, não.
  const setFilter = useCallback((f: Partial<domain.LeadFilter>) => patchFilter((old) => ({ ...old, page: 0, ...f })), []);
  const setDraft = useCallback((d: Partial<Draft>) => patchDraft((old) => ({ ...old, ...d })), []);

  const value = useMemo<Ctx>(
    () => ({
      boot, settings, setSettings, niches, sets, reloadNiches, progress, page, go, openExtraction,
      showExtraction: (id) => {
        setOpen(id);
        go("extracoes");
      },
      filter, setFilter,
      showLeads: (f) => {
        patchFilter({ ...emptyFilter, pageSize: settings.pageSize, ...f });
        go("leads");
      },
      draft, setDraft, toast, run,
    }),
    [boot, settings, niches, sets, reloadNiches, progress, page, openExtraction, filter, setFilter, draft, setDraft, toast, run],
  );

  return (
    <AppContext.Provider value={value}>
      {children}
      <Toasts items={toasts} dismiss={dismiss} />
    </AppContext.Provider>
  );
}

function Toasts({ items, dismiss }: { items: Toast[]; dismiss: (id: number) => void }) {
  const ref = useRef<HTMLDivElement>(null);
  const last = items.at(-1)?.id;
  // Reabrir o popover o coloca acima do diálogo que estiver aberto no momento.
  useEffect(() => {
    const el = ref.current;
    if (!el?.showPopover) return;
    if (el.matches(":popover-open")) el.hidePopover();
    if (last) el.showPopover();
  }, [last]);
  return (
    <div className="toasts" ref={ref} popover="manual" role="status" aria-live="polite">
      {items.map((t) => (
        <div className="toast" key={t.id}>
          {t.bad ? <CircleAlert size={17} color="var(--bad)" /> : <CircleCheck size={17} color="var(--good)" />}
          <p>{t.text}</p>
          <button className="btn ghost icon" aria-label="Dispensar aviso" onClick={() => dismiss(t.id)}>
            <X size={15} />
          </button>
        </div>
      ))}
    </div>
  );
}
