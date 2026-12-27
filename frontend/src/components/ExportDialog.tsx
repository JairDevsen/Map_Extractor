import { useState } from "react";
import { ArrowDown, ArrowUp, FolderOpen } from "lucide-react";
import { api, type domain } from "../lib/api";
import { useApp } from "../lib/context";
import { plural } from "../lib/format";
import { useLoad } from "../lib/hooks";
import { emptyFilter } from "../lib/labels";
import { Button, Dialog, Field, IconButton, Segmented } from "./ui";

export type Scope = { key: string; label: string; filter: Partial<domain.LeadFilter> };

/** Exporta um dos conjuntos oferecidos pela tela que abriu o diálogo. */
export function ExportDialog({ scopes, onClose }: { scopes: Scope[]; onClose: () => void }) {
  const { boot, settings, toast, run } = useApp();
  const [scope, setScope] = useState(scopes[0].key);
  const [format, setFormat] = useState(settings.exportFormat);
  const [dir, setDir] = useState(settings.exportDir);
  const [name, setName] = useState("");
  const [cols, setCols] = useState(settings.exportCols);
  const filter = { ...emptyFilter, ...scopes.find((s) => s.key === scope)!.filter };
  const count = useLoad(() => api.Leads({ ...filter, page: 0, pageSize: 1 }), [scope]);
  const label = (key: string) => boot.columns.find((c) => c.key === key)?.label ?? key;
  const shift = (i: number, by: number) => {
    const next = [...cols];
    [next[i], next[i + by]] = [next[i + by], next[i]];
    setCols(next);
  };

  return (
    <Dialog
      kind="modal wide"
      title="Exportar leads"
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Voltar</Button>
          <Button
            variant="primary"
            disabled={!cols.length || !count.data?.total}
            onClick={() =>
              run(async () => {
                const r = await api.Export({ name, dir, format, columns: cols, filter });
                toast(`${plural(r.rows, "lead exportado", "leads exportados")} para ${r.path}`);
                await api.OpenExportDir(r.path).catch(() => {}); // sem gerenciador de arquivos, o aviso já traz o caminho
                onClose();
              })
            }
          >
            Exportar {count.data ? plural(count.data.total, "lead", "leads") : ""}
          </Button>
        </>
      }
    >
      <div className="form-2">
        <Field label="Quais leads">
          {(id) => (
            <select id={id} className="select" value={scope} onChange={(e) => setScope(e.target.value)}>
              {scopes.map((s) => (
                <option key={s.key} value={s.key}>{s.label}</option>
              ))}
            </select>
          )}
        </Field>
        <div className="field">
          <span className="label">Formato</span>
          <Segmented label="Formato" value={format} onChange={setFormat} options={[["csv", "CSV"], ["xlsx", "Excel"], ["json", "JSON"]]} />
        </div>
        <Field label="Nome do arquivo">{(id) => <input id={id} className="input" value={name} placeholder="Leads com data e hora" onChange={(e) => setName(e.target.value)} />}</Field>
        <Field label="Pasta de destino">
          {(id) => (
            <div className="row">
              <input id={id} className="input" value={dir} onChange={(e) => setDir(e.target.value)} />
              <IconButton label="Escolher pasta" onClick={() => run(async () => setDir((await api.PickDirectory(dir)) || dir))}>
                <FolderOpen size={17} />
              </IconButton>
            </div>
          )}
        </Field>
      </div>
      <div className="form-2">
        <div className="field">
          <span className="label">Colunas disponíveis</span>
          <div className="columns-pick" style={{ gridTemplateColumns: "1fr" }}>
            {boot.columns.map((c) => (
              <label className="check" key={c.key}>
                <input type="checkbox" checked={cols.includes(c.key)} onChange={(e) => setCols(e.target.checked ? [...cols, c.key] : cols.filter((k) => k !== c.key))} />
                {c.label}
              </label>
            ))}
          </div>
        </div>
        <div className="field" style={{ alignContent: "start" }}>
          <span className="label">Ordem no arquivo</span>
          <ol style={{ display: "grid", gap: 3 }}>
            {cols.map((k, i) => (
              <li className="row" key={k}>
                <span className="grow truncate">{label(k)}</span>
                <IconButton label={`Subir ${label(k)}`} disabled={i === 0} onClick={() => shift(i, -1)}><ArrowUp size={14} /></IconButton>
                <IconButton label={`Descer ${label(k)}`} disabled={i === cols.length - 1} onClick={() => shift(i, 1)}><ArrowDown size={14} /></IconButton>
              </li>
            ))}
          </ol>
        </div>
      </div>
    </Dialog>
  );
}
