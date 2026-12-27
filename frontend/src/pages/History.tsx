import { useState } from "react";
import { FolderOpen, Trash2 } from "lucide-react";
import { api, type domain } from "../lib/api";
import { useApp } from "../lib/context";
import { duration, number, when } from "../lib/format";
import { useEvent, useLoad } from "../lib/hooks";
import { StatusBadge } from "../components/JobCard";
import { Button, ConfirmDialog, IconButton, Segmented, type Confirmation } from "../components/ui";

type Tab = "extracoes" | "validacoes" | "exportacoes";

const finished = (s: string) => s === "concluida" || s === "cancelada" || s === "erro";

export function HistoryPage() {
  const { showExtraction, showLeads, run } = useApp();
  const [tab, setTab] = useState<Tab>("extracoes");
  const [ask, setAsk] = useState<Confirmation>();
  const jobs = useLoad(api.Extractions, []);
  const vals = useLoad(api.Validations, []);
  const exps = useLoad(api.Exports, []);
  useEvent("extraction", jobs.reload);
  useEvent<domain.ValidationRun>("validation", (v) => finished(v.status) && vals.reload());
  const remove = (what: string, fn: () => Promise<unknown>, reload: () => void) =>
    setAsk({
      title: `Remover ${what} do histórico?`,
      text: "Os leads coletados continuam salvos.",
      action: "Remover do histórico",
      danger: true,
      onConfirm: () => run(fn, "Removida do histórico").then(reload),
    });
  const doneJobs = jobs.data?.filter((e) => finished(e.status)) ?? [];
  const doneVals = vals.data?.filter((v) => finished(v.status)) ?? [];

  return (
    <div className="page">
      <header className="page-head">
        <h1>Histórico</h1>
        <Segmented<Tab> label="Tipo de registro" value={tab} onChange={setTab} options={[["extracoes", "Extrações"], ["validacoes", "Validações"], ["exportacoes", "Exportações"]]} />
      </header>
      <section className="panel table-wrap" style={{ paddingBlock: 6 }}>
        {tab === "extracoes" &&
          (doneJobs.length ? (
            <table>
              <thead>
                <tr><th>Extração</th><th>Situação</th><th className="right">Novos leads</th><th className="right">Aprovadas</th><th className="right">Duplicatas</th><th className="right">Duração</th><th>Encerrada em</th><th /></tr>
              </thead>
              <tbody>
                {doneJobs.map((e) => (
                  <tr key={e.id}>
                    <td className="truncate"><button type="button" className="link-cell truncate" onClick={() => showExtraction(e.id)}>{e.name}</button></td>
                    <td><StatusBadge status={e.status} /></td>
                    <td className="right num">{number(e.counters.newLeads)}</td>
                    <td className="right num">{number(e.counters.approved)}</td>
                    <td className="right num">{number(e.counters.duplicates)}</td>
                    <td className="right num">{duration(e.elapsedMs)}</td>
                    <td className="num">{when(e.finishedAt)}</td>
                    <td className="right">
                      <IconButton label={`Remover ${e.name}`} onClick={() => remove("a extração", () => api.DeleteExtraction(e.id), jobs.reload)}><Trash2 size={15} /></IconButton>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          ) : <p className="muted" style={{ padding: 16 }}>As extrações concluídas ou canceladas ficam registradas aqui.</p>)}
        {tab === "validacoes" &&
          (doneVals.length ? (
            <table>
              <thead>
                <tr><th>Validação</th><th>Situação</th><th className="right">Mínimo</th><th className="right">Analisados</th><th className="right">Aprovados</th><th className="right">Rejeitados</th><th className="right">Indisponíveis</th><th>Encerrada em</th><th /></tr>
              </thead>
              <tbody>
                {doneVals.map((v) => (
                  <tr key={v.id}>
                    <td className="truncate"><button type="button" className="link-cell truncate" onClick={() => showLeads({ validationId: v.id })}>{v.name}</button></td>
                    <td><StatusBadge status={v.status} /></td>
                    <td className="right num">{number(v.minFollowers)}</td>
                    <td className="right num">{number(v.analyzed)}</td>
                    <td className="right num">{number(v.approved)}</td>
                    <td className="right num">{number(v.rejected)}</td>
                    <td className="right num">{number(v.unavailable)}</td>
                    <td className="num">{when(v.finishedAt)}</td>
                    <td className="right">
                      <IconButton label={`Remover ${v.name}`} onClick={() => remove("a validação", () => api.DeleteValidation(v.id), vals.reload)}><Trash2 size={15} /></IconButton>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          ) : <p className="muted" style={{ padding: 16 }}>As validações de Instagram encerradas ficam registradas aqui.</p>)}
        {tab === "exportacoes" &&
          (exps.data?.length ? (
            <table>
              <thead>
                <tr><th>Arquivo</th><th>Formato</th><th className="right">Leads</th><th>Exportado em</th><th /></tr>
              </thead>
              <tbody>
                {exps.data.map((e) => (
                  <tr key={e.id}>
                    <td className="truncate" title={e.path}>{e.path.split(/[\\/]/).pop()}</td>
                    <td>{e.format.toUpperCase()}</td>
                    <td className="right num">{number(e.rows)}</td>
                    <td className="num">{when(e.createdAt)}</td>
                    <td className="right"><Button variant="ghost" icon={<FolderOpen size={15} />} onClick={() => run(() => api.OpenExportDir(e.path))}>Abrir pasta</Button></td>
                  </tr>
                ))}
              </tbody>
            </table>
          ) : <p className="muted" style={{ padding: 16 }}>Os arquivos que você exportar ficam registrados aqui.</p>)}
      </section>
      {ask && <ConfirmDialog ask={ask} onClose={() => setAsk(undefined)} />}
    </div>
  );
}
