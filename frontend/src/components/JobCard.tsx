import { CircleAlert, CopyPlus, Pause, Play, RotateCcw, Square } from "lucide-react";
import { useState } from "react";
import { api, type domain } from "../lib/api";
import { useApp } from "../lib/context";
import { fromConfig } from "../lib/draft";
import { decimal, duration, number, plural } from "../lib/format";
import { runStatus } from "../lib/labels";
import { Badge, Button, ConfirmDialog, IconButton, Notice, Progress, type Confirmation } from "./ui";

export function StatusBadge({ status }: { status: string }) {
  const s = runStatus[status] ?? { label: status, tone: "quiet" as const };
  return <Badge tone={s.tone}>{s.label}</Badge>;
}

export const errorCount = (e: domain.Extraction) => e.tasksError + e.counters.errors;

/** Resumo de uma extração com os controles que valem para a situação dela. */
export function JobCard({ job: e, compact, onChange }: { job: domain.Extraction; compact?: boolean; onChange?: () => void }) {
  const { run, go, setDraft, showExtraction } = useApp();
  const [ask, setAsk] = useState<Confirmation>();
  const act = async (fn: () => Promise<unknown>, msg: string) => {
    await run(fn, msg);
    onChange?.();
  };
  const running = e.status === "executando" || e.status === "pendente";
  const stats: [string, number][] = [
    ["encontradas", e.counters.found],
    ["processadas", e.counters.processed],
    ["aprovadas", e.counters.approved],
    ["fora dos critérios", e.counters.discarded],
    ["duplicatas", e.counters.duplicates],
    ["fora do raio", e.counters.outOfArea],
  ];
  return (
    <div className="job">
      <div className="job-top">
        <div className="grow">
          {compact ? (
            <button type="button" className="link-cell truncate" onClick={() => showExtraction(e.id)}>
              {e.name}
            </button>
          ) : (
            <h2 className="truncate">{e.name}</h2>
          )}
          <div className="row wrap">
            <StatusBadge status={e.status} />
            <span className="muted num">
              {number(e.tasksDone)} de {plural(e.tasksTotal, "busca", "buscas")}
              {e.elapsedMs > 0 && `, ${duration(e.elapsedMs)}`}
            </span>
          </div>
        </div>
        <div className="row">
          {running && (
            <Button icon={<Pause size={15} />} onClick={() => act(() => api.PauseExtraction(e.id), "Extração pausada")}>
              Pausar
            </Button>
          )}
          {e.status === "pausada" && (
            <Button variant="primary" icon={<Play size={15} />} onClick={() => act(() => api.ResumeExtraction(e.id), "Extração retomada")}>
              Retomar
            </Button>
          )}
          {(e.status === "concluida" || e.status === "pausada") && errorCount(e) > 0 && (
            <Button icon={<RotateCcw size={15} />} onClick={() => act(() => api.RetryFailed(e.id), "Repetindo o que falhou")}>
              Repetir erros
            </Button>
          )}
          {(running || e.status === "pausada") && (
            <Button
              variant="danger"
              icon={<Square size={14} />}
              onClick={() =>
                setAsk({
                  title: "Cancelar esta extração?",
                  text: "As empresas já coletadas continuam salvas, mas as buscas restantes não poderão ser retomadas.",
                  action: "Cancelar extração",
                  danger: true,
                  onConfirm: () => act(() => api.CancelExtraction(e.id), "Extração cancelada"),
                })
              }
            >
              Cancelar
            </Button>
          )}
          {!compact && (
            <IconButton
              label="Usar como modelo para uma nova extração"
              onClick={() => {
                setDraft(fromConfig(e.config));
                go("nova");
              }}
            >
              <CopyPlus size={16} />
            </IconButton>
          )}
        </div>
      </div>
      <div className="row">
        <div className="grow">
          <Progress value={e.progress} active={e.status === "executando"} label={`Progresso de ${e.name}`} />
        </div>
        <span className="num">{decimal(e.progress * 100)}%</span>
      </div>
      <div className="job-stats muted num">
        {stats.map(([label, n]) => (
          <span key={label}>
            <b style={{ color: "var(--ink)" }}>{number(n)}</b> {label}
          </span>
        ))}
        {errorCount(e) > 0 && (
          <Badge tone="bad" icon={<CircleAlert size={14} />}>
            {plural(errorCount(e), "erro", "erros")}
          </Badge>
        )}
      </div>
      {e.reason && <Notice tone="warn">{e.reason.charAt(0).toUpperCase() + e.reason.slice(1)}</Notice>}
      {ask && <ConfirmDialog ask={ask} onClose={() => setAsk(undefined)} />}
    </div>
  );
}
