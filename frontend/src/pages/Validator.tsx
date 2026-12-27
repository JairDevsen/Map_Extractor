import { useEffect, useState } from "react";
import { BadgeCheck, Download, Pause, Play, Square } from "lucide-react";
import { api, type domain } from "../lib/api";
import { useApp } from "../lib/context";
import { instaUser, minutes, number, plural } from "../lib/format";
import { useEvent, useLoad, useThrottled } from "../lib/hooks";
import { emptyFilter, instaStatus } from "../lib/labels";
import { ExportDialog } from "../components/ExportDialog";
import { StatusBadge } from "../components/JobCard";
import { Badge, Button, Check, Field, Notice, NumberInput, Progress, Segmented } from "../components/ui";

export function Validator() {
  const { settings, setSettings, run, showLeads } = useApp();
  const runs = useLoad(api.Validations, []);
  const jobs = useLoad(api.Extractions, []);
  const [live, setLive] = useState<domain.ValidationRun>();
  const [chosen, setChosen] = useState(0);
  const [source, setSource] = useState("aprovados");
  const [minimum, setMinimum] = useState(settings.minFollowers);
  const [exporting, setExporting] = useState(false);
  const [tab, setTab] = useState("");

  const list = (runs.data ?? []).map((r) => (r.id === live?.id ? live : r));
  const current = list.find((r) => r.id === chosen) ?? list[0];
  const items = useLoad(() => (current ? api.ValidationItems(current.id) : Promise.resolve([])), [current?.id]);
  const refreshItems = useThrottled(items.reload, 1000);
  const refreshRuns = useThrottled(runs.reload, 400);
  useEvent<domain.ValidationRun>("validation", (r) => {
    setLive(r);
    if (r.id === current?.id) refreshItems();
    if (r.status !== "executando" || !list.some((x) => x.id === r.id)) refreshRuns();
  });

  const filters: Record<string, Partial<domain.LeadFilter>> = {
    aprovados: { approval: "sim" },
    pendentes: { instaStatus: "pendente" },
    todos: {},
  };
  const filter: domain.LeadFilter = { ...emptyFilter, instagram: "sim", ...(filters[source] ?? { extractionId: Number(source) }) };
  const count = useLoad(() => api.Leads({ ...filter, pageSize: 1 }), [source, current?.status]);
  const total = count.data?.total ?? 0;
  useEffect(() => setTab(""), [current?.id]);

  const enable = (validatorEnabled: boolean) => run(async () => setSettings(await api.SaveSettings({ ...settings, validatorEnabled })));
  const act = (fn: () => Promise<unknown>, msg: string) => run(async () => (await fn(), runs.reload()), msg);
  const shown = (items.data ?? []).filter((i) => !tab || i.status === tab);

  return (
    <div className="page">
      <header className="page-head">
        <div>
          <h1>Validador de Instagram</h1>
          <p>Conta os seguidores dos perfis públicos e separa quem atinge o mínimo.</p>
        </div>
        <Check label="Validador ativo" checked={settings.validatorEnabled} onChange={enable} />
      </header>

      {!settings.validatorEnabled ? (
        <Notice>O validador está desativado. Ative-o acima para iniciar novas validações; os resultados anteriores continuam nos leads.</Notice>
      ) : (
        <section className="panel">
          <div className="panel-head"><h2>Nova validação</h2></div>
          <div className="settings-grid">
            <Field label="Quais empresas">
              {(id) => (
                <select id={id} className="select" value={source} onChange={(e) => setSource(e.target.value)}>
                  <option value="aprovados">Todas as que atendem aos critérios</option>
                  <option value="pendentes">Só as ainda não validadas</option>
                  <option value="todos">Todos os leads com Instagram</option>
                  {jobs.data?.map((e) => <option key={e.id} value={e.id}>Extração: {e.name}</option>)}
                </select>
              )}
            </Field>
            <Field label="Mínimo de seguidores">{(id) => <NumberInput id={id} min={0} max={1e9} value={minimum} onChange={setMinimum} />}</Field>
          </div>
          <div className="row wrap" style={{ marginTop: 16 }}>
            <Button
              variant="primary"
              icon={<BadgeCheck size={16} />}
              disabled={total === 0}
              onClick={() =>
                run(async () => {
                  const r = await api.CreateValidation({ name: "", minFollowers: minimum, filter });
                  setChosen(r.id);
                  runs.reload();
                }, "Validação iniciada")
              }
            >
              Validar {plural(total, "perfil", "perfis")}
            </Button>
            <span className="muted">
              {total === 0
                ? "Nenhuma empresa com Instagram nesta seleção."
                : `Até ${minutes((total * (settings.validatorDelaySec + 3)) / 60)}. ${settings.reuseDays > 0 ? `Contagens dos últimos ${settings.reuseDays} dias são reaproveitadas.` : ""}`}
            </span>
          </div>
        </section>
      )}

      {current && (
        <section className="panel">
          <div className="panel-head">
            <div className="grow">
              {list.length > 1 ? (
                <select className="select" aria-label="Validação exibida" value={current.id} onChange={(e) => setChosen(Number(e.target.value))}>
                  {list.map((r) => <option key={r.id} value={r.id}>{r.name}</option>)}
                </select>
              ) : (
                <h2>{current.name}</h2>
              )}
            </div>
            <StatusBadge status={current.status} />
            {(current.status === "executando" || current.status === "pendente") && <Button icon={<Pause size={15} />} onClick={() => act(() => api.PauseValidation(current.id), "Validação pausada")}>Pausar</Button>}
            {current.status === "pausada" && <Button variant="primary" icon={<Play size={15} />} onClick={() => act(() => api.ResumeValidation(current.id), "Validação retomada")}>Retomar</Button>}
            {["executando", "pendente", "pausada"].includes(current.status) && <Button variant="danger" icon={<Square size={14} />} onClick={() => act(() => api.CancelValidation(current.id), "Validação cancelada")}>Cancelar</Button>}
          </div>
          {current.reason && <div style={{ marginBottom: 14 }}><Notice tone="warn">{current.reason.charAt(0).toUpperCase() + current.reason.slice(1)}</Notice></div>}
          <Progress value={current.total ? current.analyzed / current.total : 0} active={current.status === "executando"} label="Progresso da validação" />
          <dl className="figures" style={{ margin: "18px 0" }}>
            {([["Analisados", current.analyzed], ["Aprovados", current.approved], ["Rejeitados", current.rejected], ["Indisponíveis", current.unavailable], ["Total de perfis", current.total], ["Mínimo exigido", current.minFollowers]] as const).map(([l, n]) => (
              <div key={l}><dt>{l}</dt><dd className="num">{number(n)}</dd></div>
            ))}
          </dl>
          <div className="row wrap" style={{ marginBottom: 10 }}>
            <Segmented label="Resultado" value={tab} onChange={setTab} options={[["", "Todos"], ["aprovado", "Aprovados"], ["rejeitado", "Rejeitados"], ["indisponivel", "Indisponíveis"]]} />
            <span className="grow" />
            <Button onClick={() => showLeads({ validationId: current.id })}>Ver nos leads</Button>
            <Button icon={<Download size={15} />} disabled={current.approved === 0} onClick={() => setExporting(true)}>Exportar aprovados</Button>
          </div>
          <div className="table-wrap" style={{ maxHeight: 420 }}>
            <table>
              <thead><tr><th>Empresa</th><th>Perfil</th><th className="right">Seguidores</th><th>Resultado</th></tr></thead>
              <tbody>
                {shown.slice(0, 500).map((i) => (
                  <tr key={i.leadId}>
                    <td className="truncate">{i.name}</td>
                    <td className="truncate"><a href={i.instagram}>{instaUser(i.instagram)}</a></td>
                    <td className="right num">{i.followers >= 0 && number(i.followers)}</td>
                    <td className="truncate" title={i.message}><Badge tone={instaStatus[i.status].tone}>{instaStatus[i.status].label}</Badge> <span className="muted">{i.message}</span></td>
                  </tr>
                ))}
              </tbody>
            </table>
            {shown.length === 0 && <p className="muted" style={{ padding: 12 }}>Nenhum perfil nesta situação.</p>}
            {shown.length > 500 && <p className="muted" style={{ padding: 12 }}>Mostrando os primeiros 500. Use “Ver nos leads” para consultar todos.</p>}
          </div>
        </section>
      )}

      <Notice>Só são lidas informações públicas, sem login. Quando o Instagram exige entrar na conta, o perfil aparece como indisponível; se isso se repetir, a validação pausa.</Notice>
      {exporting && current && <ExportDialog scopes={[{ key: "v", label: `Aprovados em ${current.name}`, filter: { validationId: current.id, instaStatus: "aprovado" } }]} onClose={() => setExporting(false)} />}
    </div>
  );
}
