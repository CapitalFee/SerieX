import { useState } from 'react';
import { Button } from '@/components';
import { useWindow } from '@/windows/WindowContext';
import { useView } from '@/state/view';
import { useSession } from '@/state/session';
import { api, getHouseholdId } from '@/api/client';
import { invalidateAll, saveSection, useSection } from '@/api/hooks';
import type { Review } from '@/api/model';
import type { Section } from '@/api/types';
export default function PreferencesDialog(){
  const win=useWindow();
  const year=useSession(s=>s.year);
  const review=useSection(year,'review');
  const size=useView(s=>s.textSize);
  const trace=useView(s=>s.traceColors);
  const setSize=useView(s=>s.setTextSize);
  const setTrace=useView(s=>s.setTraceColors);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState('');
  async function mode(enabled:boolean){
    const hid=getHouseholdId();if(!hid||!year)return;
    setBusy(true);setError('');
    try{const current=await api.for(hid).get<Section<Review>>(`/y/${year}/sections/review`);await saveSection(year,'review',current.rev,{topics:{},findings:{},...current.data,preparerMode:enabled},hid);await invalidateAll();}catch(e){setError((e as Error).message);}finally{setBusy(false);}
  }
  return <div className="sxt-dlg"><div className="sxt-dlg-body"><h2>Preferences</h2>{error&&<p className="sxt-error" role="alert">{error}</p>}<fieldset><legend>Text size</legend><label><input type="radio" checked={size==='normal'} onChange={()=>setSize('normal')}/> Normal · 13 pixels</label><label><input type="radio" checked={size==='large'} onChange={()=>setSize('large')}/> Large · 15 pixels</label></fieldset><p><label><input type="checkbox" checked={trace} onChange={e=>setTrace(e.target.checked)}/> Trace colors · connect document amounts to return lines</label></p>{year&&<><p><label><input type="checkbox" checked={!!review.data?.data?.preparerMode} disabled={busy||review.isLoading} onChange={e=>void mode(e.target.checked)}/> I prepare the {year} return for others</label></p>{review.data?.data?.preparerMode&&<p>SerieX Tax doesn't file electronically. A paid preparer who expects to file more than 10 individual returns in a year must file them electronically (Internal Revenue Code section 6011(e)(3)), so use another service for those. Form 8867 (the due-diligence checklist) and Form 8948 aren't included.</p>}</>}<p>Your federal return stays on this computer. Plans never change the documents or details of your return.</p></div><div className="sxt-dlg-foot"><span className="sxt-spacer"/><Button variant="primary" label="Done" onClick={()=>void win.close()} disabled={busy}/></div></div>;
}
