import { GitMerge } from "lucide-react";
import { api, type domain } from "../lib/api";
import { useApp } from "../lib/context";
import { useLoad } from "../lib/hooks";
import { hostOf, instaUser } from "../lib/format";
import { Button, Dialog } from "./ui";

export function DuplicateReview({ onClose, onChange }: { onClose: () => void; onChange: () => void }) {
  const { run } = useApp();
  const pairs = useLoad(api.DuplicatePairs, []);
  const resolve = (id: number, merge: boolean) =>
    run(async () => {
      await api.ResolveDuplicate(id, merge);
      pairs.reload();
      onChange();
    }, merge ? "Registros unidos" : "Mantidas como empresas diferentes");
  return (
    <Dialog kind="modal wide" title="Possíveis duplicatas" onClose={onClose}>
      <p className="muted">Estes registros têm dados em comum, mas não o bastante para uma decisão automática. Ao unir, nenhum dado preenchido é perdido.</p>
      {pairs.data?.map((p) => (
        <div className="pair" key={p.id}>
          <div className="pair-sides">
            <Side lead={p.a} />
            <Side lead={p.b} />
          </div>
          <div className="row wrap">
            <span className="muted grow">{p.reason.charAt(0).toUpperCase() + p.reason.slice(1)}</span>
            <Button onClick={() => resolve(p.id, false)}>São diferentes</Button>
            <Button variant="primary" icon={<GitMerge size={15} />} onClick={() => resolve(p.id, true)}>Unir registros</Button>
          </div>
        </div>
      ))}
      {pairs.data?.length === 0 && <p>Nenhuma duplicata aguardando revisão.</p>}
    </Dialog>
  );
}

function Side({ lead: l }: { lead: domain.Lead }) {
  return (
    <dl className="detail-list" style={{ alignContent: "start" }}>
      <dt>Nome</dt><dd><strong>{l.name}</strong></dd>
      <dt>Telefone</dt><dd>{l.phone || "Não informado"}</dd>
      <dt>Endereço</dt><dd>{l.address || l.city || "Não informado"}</dd>
      <dt>Website</dt><dd>{l.website ? hostOf(l.website) : "Não informado"}</dd>
      <dt>Instagram</dt><dd>{l.instagram ? instaUser(l.instagram) : "Não informado"}</dd>
    </dl>
  );
}
