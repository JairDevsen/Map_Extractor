import { useEffect, useState } from "react";
import { MapPinned } from "lucide-react";
import { api, type domain, type worker } from "../lib/api";
import { useApp } from "../lib/context";
import { number, when } from "../lib/format";
import { useEvent, useLoad, useThrottled } from "../lib/hooks";
import { errorCount, JobCard, StatusBadge } from "../components/JobCard";
import { Badge, Button, Empty, Notice, Segmented } from "../components/ui";

type Tab = "" | "executando" | "pendente" | "concluida" | "erro";

export function Extractions() {
  const { go, progress, openExtraction } = useApp();
  const list = useLoad(api.Extractions, []);
  useEvent("extraction", list.reload);
  const live = new Map(progress.extractions.map((e) => [e.id, e]));
  const all = (list.data ?? []).map((e) => live.get(e.id) ?? e);
  const open = all.filter((e) => ["executando", "pendente", "pausada"].includes(e.status));
  // As abertas ficam aqui; das encerradas, só a mais recente ou a escolhida.
  const [chosen, setChosen] = useState(openExtraction);
  useEffect(() => setChosen(openExtraction), [openExtraction]);
  const current = all.find((e) => e.id === chosen) ?? open[0] ?? all[0];
  const shown = [...open, ...all.filter((e) => !open.includes(e)).slice(0, 8)];
  if (current && !shown.includes(current)) shown.push(current);

  if (list.error) return <div className="page"><Notice tone="error">{list.error}</Notice></div>;
  if (!list.data) return null;
  return (
    <div className="page">
      <header className="page-head">
        <h1>Extrações</h1>
        <Button variant="primary" icon={<MapPinned size={16} />} onClick={() => go("nova")}>
          Nova extração
        </Button>
      </header>
      {!current ? (
        <div className="panel">
          <Empty title="Nenhuma extração ainda" text="Quando você iniciar uma pesquisa, o andamento, os erros e cada busca aparecem aqui." />
        </div>
      ) : (
        <>
          <section className="panel table-wrap" style={{ paddingBlock: 6 }}>
            <table>
              <thead>
                <tr>
                  <th>Extração</th>
                  <th>Situação</th>
                  <th className="right">Progresso</th>
                  <th className="right">Aprovadas</th>
                  <th className="right">Erros</th>
                  <th>Criada em</th>
                </tr>
              </thead>
              <tbody>
                {shown.map((e) => (
                  <tr key={e.id} className={e.id === current.id ? "selected" : ""}>
                    <td className="truncate">
                      <button type="button" className="link-cell truncate" aria-pressed={e.id === current.id} onClick={() => setChosen(e.id)}>
                        {e.name}
                      </button>
                    </td>
                    <td><StatusBadge status={e.status} /></td>
                    <td className="right num">{number(e.progress * 100)}%</td>
                    <td className="right num">{number(e.counters.approved)}</td>
                    <td className="right num">{number(errorCount(e))}</td>
                    <td className="num">{when(e.createdAt)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
          <Detail key={current.id} job={current} workers={progress.workers} onChange={list.reload} />
        </>
      )}
    </div>
  );
}

const PAGE = 100;

function Detail({ job, workers, onChange }: { job: domain.Extraction; workers: worker.WorkerState[]; onChange: () => void }) {
  const { showLeads } = useApp();
  const [tab, setTab] = useState<Tab>("");
  const [limit, setLimit] = useState(PAGE);
  const tasks = useLoad(() => api.ExtractionTasks(job.id, tab, limit, 0), [job.id, tab, limit, job.status]);
  const logs = useLoad(() => api.ExtractionLogs(job.id, ""), [job.id]);
  const refreshTasks = useThrottled(tasks.reload, 1200);
  const refreshLogs = useThrottled(logs.reload, 500);
  useEvent<worker.Progress>("progress", (p) => p.extractions.some((e) => e.id === job.id) && refreshTasks());
  useEvent<domain.LogEntry>("log", (l) => l.extractionId === job.id && refreshLogs());
  const mine = workers.filter((w) => w.extractionId === job.id);

  return (
    <>
      <section className="panel">
        <JobCard job={job} onChange={onChange} />
        <div style={{ marginTop: 14 }}>
          <Button onClick={() => showLeads({ extractionId: job.id })}>Ver as empresas desta extração</Button>
        </div>
      </section>

      {mine.length > 0 && (
        <section className="panel">
          <div className="panel-head"><h2>Agora</h2></div>
          <div className="workers">
            {mine.map((w) => (
              <div className="worker" key={w.id}>
                <span className="muted num">Worker {w.id}</span>
                <Badge tone="info">{w.state.charAt(0).toUpperCase() + w.state.slice(1)}</Badge>
                <span className="grow truncate">{w.company || `${w.term} em ${w.region}`}</span>
                <span className="muted truncate">
                  {w.niche}, {w.region}
                  {w.attempt > 1 && `, tentativa ${w.attempt}`}
                </span>
              </div>
            ))}
          </div>
        </section>
      )}

      <section className="panel">
        <div className="panel-head">
          <h2>Buscas</h2>
          <Segmented<Tab> label="Situação das buscas" value={tab} onChange={(t) => (setTab(t), setLimit(PAGE))} options={[["", "Todas"], ["executando", "Em andamento"], ["pendente", "Pendentes"], ["concluida", "Concluídas"], ["erro", "Com erro"]]} />
        </div>
        {tasks.data?.length ? (
          <div className="table-wrap" style={{ maxHeight: 420 }}>
            <table>
              <thead>
                <tr>
                  <th>Termo</th>
                  <th>Nicho</th>
                  <th>Região</th>
                  <th>Situação</th>
                  <th className="right">Encontradas</th>
                  <th className="right">Processadas</th>
                  <th className="right">Duplicatas</th>
                  <th className="right">Tentativas</th>
                </tr>
              </thead>
              <tbody>
                {tasks.data.map((t) => (
                  <tr key={t.id} title={t.error || undefined}>
                    <td className="truncate">{t.term}{t.depth > 0 && <span className="muted"> (área dividida)</span>}</td>
                    <td className="truncate">{t.niche}</td>
                    <td className="truncate">{t.regionName}</td>
                    <td className="truncate"><StatusBadge status={t.status} />{t.status === "erro" && <span className="muted"> {t.error}</span>}</td>
                    <td className="right num">{number(t.counters.found)}</td>
                    <td className="right num">{number(t.counters.processed)}</td>
                    <td className="right num">{number(t.counters.duplicates)}</td>
                    <td className="right num">{t.attempts + (t.startedAt && t.status !== "erro" ? 1 : 0)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            {tasks.data.length === limit && limit < 500 && (
              <Button variant="ghost" onClick={() => setLimit(500)}>Mostrar mais buscas</Button>
            )}
          </div>
        ) : (
          <p className="muted">Nenhuma busca nesta situação.</p>
        )}
      </section>

      <section className="panel">
        <div className="panel-head"><h2>Ocorrências</h2></div>
        {logs.data?.length ? (
          <ul style={{ display: "grid", gap: 7, maxHeight: 280, overflow: "auto" }}>
            {logs.data.map((l) => (
              <li key={l.id} className="row" style={{ alignItems: "baseline" }}>
                <span className="muted num" style={{ flex: "none" }}>{when(l.at)}</span>
                <Badge tone={l.level === "erro" ? "bad" : l.level === "aviso" ? "warn" : "quiet"}>{l.level.charAt(0).toUpperCase() + l.level.slice(1)}</Badge>
                <span className="selectable" style={{ overflowWrap: "anywhere" }}>{l.message}</span>
              </li>
            ))}
          </ul>
        ) : (
          <p className="muted">Nenhum erro ou aviso até agora.</p>
        )}
      </section>
    </>
  );
}
