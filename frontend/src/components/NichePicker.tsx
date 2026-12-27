import { useEffect, useRef, useState } from "react";
import { Layers, Plus, Save, Trash2, X } from "lucide-react";
import { api, type domain } from "../lib/api";
import { useApp } from "../lib/context";
import { Button, IconButton, TagInput, useDismiss } from "./ui";

const fold = (s: string) => s.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase().trim();

export function NichePicker({ value, onChange }: { value: domain.Niche[]; onChange: (v: domain.Niche[]) => void }) {
  const { niches, sets, reloadNiches, run } = useApp();
  const [text, setText] = useState("");
  const [open, setOpen] = useState(false);
  const [setName, setSetName] = useState("");
  const [naming, setNaming] = useState(false);
  const ref = useDismiss(open, () => setOpen(false));

  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (open) list.current?.scrollIntoView?.({ block: "nearest" });
  }, [open]);

  const chosen = new Set(value.map((n) => fold(n.name)));
  const q = fold(text);
  const matches = niches.filter((n) => [n.name, ...n.keywords].some((t) => fold(t).includes(q)));
  const exact = niches.some((n) => fold(n.name) === q) || chosen.has(q);

  const add = (n: domain.Niche) => {
    if (!chosen.has(fold(n.name))) onChange([...value, { ...n, keywords: [...n.keywords] }]);
    setText("");
  };
  const remove = (name: string) => onChange(value.filter((n) => n.name !== name));
  const create = () => {
    const name = text.trim();
    if (name) add({ id: 0, name, keywords: [], custom: true });
  };
  const savedOf = (n: domain.Niche) => niches.find((s) => fold(s.name) === fold(n.name));

  return (
    <>
      <div className="popover-anchor" ref={ref}>
        <input
          className="input"
          aria-label="Adicionar nicho"
          placeholder="Escolha ou digite um nicho novo"
          value={text}
          onFocus={() => setOpen(true)}
          onClick={() => setOpen(true)}
          onChange={(e) => {
            setText(e.target.value);
            setOpen(true);
          }}
          onKeyDown={(e) => {
            if (e.key !== "Enter" || !q) return;
            const hit = niches.find((n) => fold(n.name) === q);
            if (hit) add(hit);
            else create();
          }}
        />
        {open && (
          <div className="popover" ref={list}>
            {q && !exact && (
              <button type="button" className="option" onClick={create}>
                <Plus size={15} /> Criar “{text.trim()}”
              </button>
            )}
            {matches.map((n) => (
              <div className="row" key={n.id} style={{ gap: 0 }}>
                <label className="option">
                  <input type="checkbox" checked={chosen.has(fold(n.name))} onChange={(e) => (e.target.checked ? add(n) : remove(value.find((v) => fold(v.name) === fold(n.name))!.name))} />
                  <span className="truncate">{n.name}</span>
                </label>
                {n.custom && (
                  <IconButton label={`Excluir ${n.name} das sugestões`} onClick={() => run(async () => (await api.DeleteNiche(n.id), await reloadNiches()))}>
                    <Trash2 size={14} />
                  </IconButton>
                )}
              </div>
            ))}
          </div>
        )}
      </div>

      {sets.length > 0 && (
        <div className="tags" aria-label="Combinações salvas">
          {sets.map((s) => (
            <span className="tag" key={s.id}>
              <button type="button" style={{ width: "auto", color: "var(--ink)", display: "inline-flex", gap: 5 }} title="Usar esta combinação" onClick={() => onChange(s.niches)}>
                <Layers size={13} /> {s.name}
              </button>
              <button type="button" aria-label={`Excluir a combinação ${s.name}`} onClick={() => run(async () => (await api.DeleteNicheSet(s.id), await reloadNiches()))}>
                <X size={12} />
              </button>
            </span>
          ))}
        </div>
      )}

      {value.map((n, i) => {
        const saved = savedOf(n);
        const changed = !saved || saved.keywords.join("|") !== n.keywords.join("|");
        return (
          <div className="niche-row" key={n.name}>
            <div className="row">
              <strong className="grow truncate">{n.name}</strong>
              {changed && (
                <IconButton label={saved ? "Guardar estes termos nas sugestões" : "Guardar este nicho nas sugestões"} onClick={() => run(async () => (await api.SaveNiche(n), await reloadNiches()), "Nicho guardado")}>
                  <Save size={15} />
                </IconButton>
              )}
              <IconButton label={`Remover ${n.name}`} onClick={() => remove(n.name)}>
                <X size={15} />
              </IconButton>
            </div>
            <TagInput value={n.keywords} placeholder="Sinônimos que também serão pesquisados" onChange={(keywords) => onChange(value.map((v, j) => (j === i ? { ...v, keywords } : v)))} />
          </div>
        );
      })}

      {value.length > 1 &&
        (naming ? (
          <div className="row">
            <input className="input" autoFocus aria-label="Nome da combinação" placeholder="Nome da combinação" value={setName} onChange={(e) => setSetName(e.target.value)} />
            <Button
              onClick={async () => {
                if (await run(async () => (await api.SaveNicheSet({ id: 0, name: setName, niches: value }), await reloadNiches()), "Combinação salva")) {
                  setNaming(false);
                  setSetName("");
                }
              }}
            >
              Salvar
            </Button>
          </div>
        ) : (
          <div>
            <Button variant="ghost" icon={<Layers size={16} />} onClick={() => setNaming(true)}>
              Salvar esta combinação de nichos
            </Button>
          </div>
        ))}
    </>
  );
}
