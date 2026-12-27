import { useEffect, useState } from "react";
import { AtSign, Copy, Globe, MapPin, Trash2 } from "lucide-react";
import { api, openLink, type domain } from "../lib/api";
import { ClipboardSetText } from "../../wailsjs/runtime/runtime";
import { useApp } from "../lib/context";
import { hostOf, instaUser, number, when } from "../lib/format";
import { useLoad } from "../lib/hooks";
import { instaStatus, leadStatus } from "../lib/labels";
import { Badge, Button, ConfirmDialog, Dialog, Field, Notice, TagInput, type Confirmation } from "./ui";

export const mapLink = (l: domain.Lead) =>
  l.mapsUrl.startsWith("http") ? l.mapsUrl : `https://www.google.com/maps/search/?api=1&query=${encodeURIComponent(l.hasGeo ? `${l.lat},${l.lng}` : `${l.name} ${l.address || l.city}`)}`;

export const copy = async (text: string) => {
  if (!(await ClipboardSetText(text))) throw new Error("não foi possível copiar");
};

export function LeadDrawer({ id, onClose, onChange }: { id: number; onClose: () => void; onChange: () => void }) {
  const { run, toast } = useApp();
  const loaded = useLoad(() => api.Lead(id), [id]);
  const [lead, setLead] = useState<domain.Lead>();
  const [ask, setAsk] = useState<Confirmation>();
  const original = loaded.data?.lead;
  useEffect(() => setLead(original), [original]);
  const dirty = !!lead && JSON.stringify(lead) !== JSON.stringify(original);
  const set = (p: Partial<domain.Lead>) => setLead((l) => l && { ...l, ...p });
  const close = () =>
    dirty ? setAsk({ title: "Descartar as alterações?", text: "Você editou esta empresa e ainda não salvou.", action: "Descartar", danger: true, onConfirm: async () => onClose() }) : onClose();

  if (loaded.error) return <Dialog kind="drawer" title="Empresa" onClose={onClose}><Notice tone="error">{loaded.error}</Notice></Dialog>;
  if (!lead || !original) return null;
  const input = (key: "name" | "phone" | "address" | "city" | "state" | "niche" | "website" | "instagram", label: string, className = "") => (
    <Field label={label} className={className}>{(fid) => <input id={fid} className="input" value={lead[key]} onChange={(e) => set({ [key]: e.target.value })} />}</Field>
  );

  return (
    <Dialog
      kind="drawer"
      title={original.name}
      onClose={close}
      footer={
        <>
          <Button
            variant="ghost danger"
            icon={<Trash2 size={15} />}
            onClick={() => setAsk({ title: "Excluir esta empresa?", text: `${original.name} será apagada deste computador, com observações e etiquetas.`, action: "Excluir empresa", danger: true, onConfirm: async () => { if (await run(() => api.DeleteLeads([id]), "Empresa excluída")) { onChange(); onClose(); } } })}
          >
            Excluir
          </Button>
          <span className="grow" />
          <Button variant="primary" disabled={!dirty} onClick={() => run(async () => { await api.UpdateLead(lead); loaded.reload(); onChange(); }, "Alterações salvas")}>
            Salvar alterações
          </Button>
        </>
      }
    >
      <div className="row wrap">
        {original.phone && <Button icon={<Copy size={15} />} onClick={() => run(() => copy(original.phone), "Telefone copiado")}>{original.phone}</Button>}
        {original.website && <Button icon={<Globe size={15} />} onClick={() => run(() => openLink(original.website))}>{hostOf(original.website)}</Button>}
        {original.instagram && <Button icon={<AtSign size={15} />} onClick={() => run(() => openLink(original.instagram))}>{instaUser(original.instagram).slice(1)}</Button>}
        <Button icon={<MapPin size={15} />} onClick={() => run(() => openLink(mapLink(original)))}>Ver no mapa</Button>
      </div>

      {!original.approved && <Notice tone="warn">Fora dos critérios da extração: {original.discardReason.toLowerCase() || "motivo não registrado"}.</Notice>}

      <Field label="Status">
        {(fid) => (
          <select id={fid} className="select" value={lead.status} onChange={(e) => set({ status: e.target.value })}>
            {Object.entries(leadStatus).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
          </select>
        )}
      </Field>
      <Field label="Etiquetas">{(fid) => <TagInput id={fid} value={lead.tags} onChange={(tags) => set({ tags })} placeholder="Digite e aperte Enter" />}</Field>
      <Field label="Observações">{(fid) => <textarea id={fid} className="textarea" value={lead.notes} onChange={(e) => set({ notes: e.target.value })} />}</Field>

      <h3>Dados da empresa</h3>
      <div className="form-2">
        {input("name", "Nome", "full")}
        {input("phone", "Telefone")}
        {input("niche", "Nicho")}
        {input("address", "Endereço", "full")}
        {input("city", "Cidade")}
        {input("state", "Estado")}
        {input("website", "Website", "full")}
        {input("instagram", "Instagram", "full")}
      </div>

      <h3>Origem</h3>
      <dl className="detail-list">
        <dt>Seguidores</dt>
        <dd className="num">
          {original.followers >= 0 ? number(original.followers) : "Não verificado"}{" "}
          {original.instaStatus && <Badge tone={instaStatus[original.instaStatus].tone}>{instaStatus[original.instaStatus].label}</Badge>}
          {original.followers >= 0 && original.instaChecked > 0 && <span className="muted"> em {when(original.instaChecked)}</span>}
        </dd>
        {original.category && <><dt>Categoria no Maps</dt><dd>{original.category}</dd></>}
        {original.hasGeo && (
          <>
            <dt>Coordenadas</dt>
            <dd className="num">
              <button type="button" className="link-cell" title="Copiar coordenadas" onClick={() => copy(`${original.lat}, ${original.lng}`).then(() => toast("Coordenadas copiadas"))}>{original.lat.toFixed(5)}, {original.lng.toFixed(5)}</button>
            </dd>
          </>
        )}
        <dt>Coletada em</dt>
        <dd className="num">{when(original.collectedAt)}</dd>
      </dl>
      {loaded.data!.sources.length > 0 && (
        <ul style={{ display: "grid", gap: 6 }}>
          {loaded.data!.sources.map((s) => (
            <li key={s.extractionId + s.niche}>
              {s.extractionName}: {s.niche}, {s.region}. <span className="muted">{s.approved ? "Atendeu aos critérios" : s.reason}</span>
            </li>
          ))}
        </ul>
      )}
      {ask && <ConfirmDialog ask={ask} onClose={() => setAsk(undefined)} />}
    </Dialog>
  );
}
