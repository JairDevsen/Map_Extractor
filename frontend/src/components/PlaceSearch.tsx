import { useEffect, useRef, useState } from "react";
import { Loader, MapPin, Search } from "lucide-react";
import { api, errorText, type geocode } from "../lib/api";
import { useDebounced } from "../lib/hooks";
import { useDismiss } from "./ui";

export function PlaceSearch({ onPick }: { onPick: (p: geocode.Place) => void }) {
  const [text, setText] = useState("");
  const [items, setItems] = useState<geocode.Place[]>([]);
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const query = useDebounced(text.trim(), 250);
  const seq = useRef(0);
  const ref = useDismiss(open, () => setOpen(false));

  const show = async (load: () => Promise<geocode.Place[]>, explicit: boolean) => {
    const id = ++seq.current;
    setBusy(true);
    try {
      const found = await load();
      if (id !== seq.current) return;
      setItems(found);
      setMessage(found.length ? "" : explicit ? "Nenhum local encontrado. Confira a grafia ou clique no mapa." : "Aperte Enter para buscar o endereço completo.");
    } catch (e) {
      if (id === seq.current) {
        setItems([]);
        setMessage(errorText(e));
      }
    } finally {
      if (id === seq.current) {
        setBusy(false);
        setActive(0);
        setOpen(true);
      }
    }
  };

  useEffect(() => {
    if (query.length < 2) {
      seq.current++;
      setItems([]);
      setOpen(false);
      setBusy(false);
      return;
    }
    void show(() => api.SuggestPlaces(query), false);
  }, [query]); // eslint-disable-line react-hooks/exhaustive-deps

  const pick = (p: geocode.Place) => {
    seq.current++;
    onPick(p);
    setText("");
    setOpen(false);
  };

  return (
    <div className="map-search popover-anchor" ref={ref}>
      <div className="with-icon">
        {busy ? <Loader size={17} className="spin" /> : <Search size={17} />}
        <input
          className="input"
          role="combobox"
          aria-expanded={open}
          aria-controls="sugestoes"
          aria-label="Buscar cidade, bairro ou endereço"
          placeholder="Buscar cidade, bairro ou endereço"
          value={text}
          onChange={(e) => setText(e.target.value)}
          onFocus={() => (items.length || message) && text && setOpen(true)}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown" || e.key === "ArrowUp") {
              e.preventDefault();
              if (items.length) setActive((a) => (a + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length);
            } else if (e.key === "Enter" && text.trim()) {
              if (open && items[active]) pick(items[active]);
              else void show(() => api.SearchPlaces(text.trim()), true);
            }
          }}
        />
      </div>
      {open && (
        <div className="popover" id="sugestoes" role="listbox">
          {items.map((p, i) => (
            <button type="button" key={i} role="option" aria-selected={i === active} className={`option ${i === active ? "active" : ""}`} onMouseEnter={() => setActive(i)} onClick={() => pick(p)}>
              <MapPin size={15} color="var(--muted)" />
              <span className="grow truncate">{p.label}</span>
              {p.source === "municipio" && <span className="muted small">município</span>}
            </button>
          ))}
          {message && <p className="option muted">{message}</p>}
          {items.length > 0 && text.trim().length > 3 && (
            <button type="button" className="option muted" onClick={() => show(() => api.SearchPlaces(text.trim()), true)}>
              <Search size={15} /> Buscar “{text.trim()}” como endereço
            </button>
          )}
        </div>
      )}
    </div>
  );
}
