import { Component, useEffect, type ReactNode } from "react";
import { AtSign, Building2, History, LayoutDashboard, ListChecks, MapPinned, Settings as Gear } from "lucide-react";
import { api, openLink } from "./lib/api";
import { AppProvider, useApp, type Page } from "./lib/context";
import { decimal } from "./lib/format";
import { useLoad } from "./lib/hooks";
import { Button, Empty, Progress } from "./components/ui";
import { Dashboard } from "./pages/Dashboard";
import { NewExtraction } from "./pages/NewExtraction";
import { Extractions } from "./pages/Extractions";
import { Leads } from "./pages/Leads";
import { Validator } from "./pages/Validator";
import { HistoryPage } from "./pages/History";
import { SettingsPage } from "./pages/Settings";

const nav: [Page, string, typeof Gear][] = [
  ["painel", "Dashboard", LayoutDashboard],
  ["nova", "Nova extração", MapPinned],
  ["extracoes", "Extrações", ListChecks],
  ["leads", "Leads", Building2],
  ["validador", "Validador de Instagram", AtSign],
  ["historico", "Histórico", History],
  ["configuracoes", "Configurações", Gear],
];

export function Root() {
  const boot = useLoad(api.Bootstrap, []);
  // Links nunca navegam a janela do aplicativo: abrem no navegador do usuário.
  useEffect(() => {
    const click = (e: MouseEvent) => {
      const a = (e.target as Element).closest?.("a[href]");
      if (!a) return;
      e.preventDefault();
      const href = a.getAttribute("href")!;
      if (/^https?:/.test(href)) void openLink(href);
    };
    document.addEventListener("click", click);
    return () => document.removeEventListener("click", click);
  }, []);
  if (boot.error)
    return (
      <Empty title="Não foi possível carregar os dados" text={boot.error}>
        <Button onClick={boot.reload}>Tentar de novo</Button>
      </Empty>
    );
  if (!boot.data) return null;
  return (
    <AppProvider boot={boot.data}>
      <Shell />
    </AppProvider>
  );
}

function Shell() {
  const { page, go, progress } = useApp();
  const active = progress.extractions.filter((e) => e.status === "executando");
  return (
    <div className="app">
      <nav className="sidebar" aria-label="Principal">
        <div className="brand">
          <svg width="22" height="28" viewBox="0 0 30 38" aria-hidden="true">
            <path d="M15 37C15 37 28 23 28 14A13 13 0 1 0 2 14C2 23 15 37 15 37Z" fill="var(--marker)" />
            <circle cx="15" cy="14" r="5" fill="var(--surface)" />
          </svg>
          <span>Map Extractor</span>
        </div>
        {nav.map(([id, label, Icon]) => (
          <button key={id} type="button" className="nav-item" title={label} aria-current={page === id ? "page" : undefined} onClick={() => go(id)}>
            <Icon size={18} />
            <span>{label}</span>
            {id === "extracoes" && progress.extractions.length > 0 && <span className="count num">{progress.extractions.length}</span>}
          </button>
        ))}
        {active[0] && (
          <button type="button" className="sidebar-status" onClick={() => go("extracoes")}>
            <strong className="truncate">{active[0].name}</strong>
            <Progress value={active[0].progress} active label="Progresso da extração atual" />
            <span className="muted num">{decimal(active[0].progress * 100)}% concluído</span>
          </button>
        )}
      </nav>
      <main key={page}>
        <Boundary>
          {page === "painel" && <Dashboard />}
          {page === "nova" && <NewExtraction />}
          {page === "extracoes" && <Extractions />}
          {page === "leads" && <Leads />}
          {page === "validador" && <Validator />}
          {page === "historico" && <HistoryPage />}
          {page === "configuracoes" && <SettingsPage />}
        </Boundary>
      </main>
    </div>
  );
}

/** Um erro em uma tela não derruba o aplicativo: a navegação continua. */
class Boundary extends Component<{ children: ReactNode }, { error?: Error }> {
  state: { error?: Error } = {};
  static getDerivedStateFromError(error: Error) {
    return { error };
  }
  render() {
    if (!this.state.error) return this.props.children;
    return (
      <Empty title="Esta tela encontrou um erro" text={`${this.state.error.message}. Seus dados estão salvos.`}>
        <Button onClick={() => this.setState({ error: undefined })}>Recarregar a tela</Button>
      </Empty>
    );
  }
}
