import { useHistory, yearHistory, travelHistory } from '@/state/history';
import { invalidateAll } from '@/api/hooks';
import { Button } from '@/components';

export default function ChangeHistoryWindow({year}:{year:number}) {
  useHistory(s=>s.version);
  const busy=useHistory(s=>s.busy);
  const error=useHistory(s=>s.error);
  const history=yearHistory(year);
  return <div className="sxt-workspace"><div className="sxt-toolbar"><h2>Change history · {year}</h2><span className="sxt-spacer"/><Button label="Undo" disabled={busy||history.cursor===0} onClick={()=>void travelHistory(year,'undo',invalidateAll)}/><Button label="Redo" disabled={busy||history.cursor===history.entries.length} onClick={()=>void travelHistory(year,'redo',invalidateAll)}/></div><p>The last 50 changes to documents, details and plans are kept for this browser session. Your return is figured again after Undo or Redo.</p>{error&&<p className="sxt-error" role="alert">{error}</p>}{!history.entries.length?<p>No changes yet. Changes you save in this year appear here.</p>:<ol className="sxt-history-list">{[...history.entries].reverse().map((entry,reverseIndex)=>{const index=history.entries.length-reverseIndex-1;const undone=index>=history.cursor;return <li key={entry.id} className={undone?'sxt-history-undone':''}><div><b>{entry.label}</b><small>{new Date(entry.at).toLocaleString('en-US')}{undone?' · Undone':''}</small>{entry.beforeResult&&entry.afterResult&&<span>{entry.beforeResult} → {entry.afterResult}</span>}</div><Button small label="Undo to here" disabled={busy||undone} onClick={()=>void travelHistory(year,'undo',invalidateAll,index)}/></li>;})}</ol>}</div>;
}
