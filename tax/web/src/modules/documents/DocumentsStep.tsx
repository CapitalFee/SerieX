import { useEffect, useRef, useState } from 'react';
import type { AnyTaxDocument } from '@/api/types';
import { api, getHouseholdId } from '@/api/client';
import type { KindInfo, People, PayStub, FormW2 } from '@/api/model';
import type { BoxDestination, Finding, LastYearBox, Line, PayStubEstimate, RoughNumbers, Target, YearResult } from '@/api/engine';
import { createDocument, deleteDocument, invalidateAll, saveDocument, useDocuments, useHouseholdSection, useYearBundle, useYearCatalog, useSection } from '@/api/hooks';
import { useRoughNumbers, useYearResult } from '@/api/engineHooks';
import { Button, Checkbox, Field, MoneyField, NumberField, Select, Spinner, TextField, confirmBox, showDialog, toast, useHotkeys } from '@/components';
import { openYear } from '@/state/session';
import { openWindow } from '@/windows/windowStore';
import { CatalogEditor, emptyRecord, personOptions, type EntryRecord } from './CatalogEditor';
import { useEntryDraft } from './useEntryDraft';
import { useEntryTargetFocus } from './useEntryTargetFocus';
import './documents.css';

const groups: Record<string,string> = {work:'Work',investments:'Investments',retirement:'Retirement and Social Security',home:'Home and car',school:'School',health:'Health',government:'Government',selfEmployed:'Self-employed',other:'Other'};
const statusWords: Record<string,string> = {paper:'Received',estimate:'Estimate',expected:'Expected',notComing:'Not coming this year'};
const dollars = (number:number) => number.toLocaleString('en-US',{style:'currency',currency:'USD',maximumFractionDigits:0});

export default function DocumentsStep({year}:{year:number}) {
  const documents=useDocuments(year);
  const catalog=useYearCatalog(year);
  const people=useHouseholdSection('people');
  const result=useYearResult(year);
  const bundle=useYearBundle(year);
  const review=useSection(year,'review');const signedOff=!!review.data?.data?.signOff;const locked=!!result.data?.filed||signedOff;
  const [selected,setSelected]=useState<number|null>(null);
  const [focus,setFocus]=useState('');const [focusSequence,setFocusSequence]=useState(0);
  useEntryTargetFocus(year,'documents',focus,focusSequence);
  const [trace,setTrace]=useState<Line|null>(null);
  const guard=useRef<()=>Promise<boolean>>(async()=>true);
  const list=documents.data ?? [];
  const selectedDocument=list.find((doc)=>doc.id===selected) ?? list[0];
  useEffect(()=>{
    const target=async(event:Event)=>{
      const detail=(event as CustomEvent<{year:number;target:Target}>).detail;
      if(detail.year!==year)return;
      if(!await guard.current())return;
      if(detail.target.documentId)setSelected(detail.target.documentId);
      if(detail.target.field){setFocus(detail.target.field);setFocusSequence((n)=>n+1);}
    };
    window.addEventListener('sxt:target',target);
    try {const pending=sessionStorage.getItem('sxt.pendingTarget');if(pending){const detail=JSON.parse(pending);if(detail.year===year && detail.target?.documentId){target(new CustomEvent('sxt:target',{detail}));sessionStorage.removeItem('sxt.pendingTarget');}}}catch{}
    return()=>window.removeEventListener('sxt:target',target);
  },[year]);
  const add=async()=>{
    if(!catalog.data||locked||!await guard.current())return;
    void showDialog<number|null>({title:'Add a document',width:640,cancelValue:null,render:(close)=><AddDocument year={year} kinds={catalog.data!.kinds} people={people.data?.data} onDone={close}/>}).then((id)=>{if(id)setSelected(id);});
  };
  const move=async(delta:number)=>{if(!await guard.current())return;const index=list.findIndex((doc)=>doc.id===selectedDocument?.id);setSelected(list[Math.max(0,Math.min(list.length-1,index+delta))]?.id ?? null);};
  useEffect(()=>{
    const addFromMenu=(event:Event)=>{if((event as CustomEvent<{year:number}>).detail?.year===year)void add();};
    const roughFromMenu=(event:Event)=>{if((event as CustomEvent<{year:number}>).detail?.year!==year||locked)return;void guard.current().then((canLeave)=>{if(canLeave)void showDialog({title:'Rough numbers · plan in about 2 minutes',width:660,cancelValue:null,render:(close)=><RoughNumbersEditor year={year} people={people.data?.data} onDone={()=>close(null)}/>});});};
    window.addEventListener('sxt:add-document',addFromMenu);window.addEventListener('sxt:rough-numbers',roughFromMenu);
    return()=>{window.removeEventListener('sxt:add-document',addFromMenu);window.removeEventListener('sxt:rough-numbers',roughFromMenu);};
  },[year,catalog.data,locked,people.data]);
  useHotkeys({'alt+a':add,'ctrl+arrowdown':()=>move(1),'ctrl+arrowup':()=>move(-1)},[list,selectedDocument?.id,catalog.data,locked]);
  if(documents.isLoading || catalog.isLoading)return <Spinner center label="Loading your documents…"/>;
  if(documents.error || catalog.error)return <div className="sxt-workspace sxt-error" role="alert">{((documents.error || catalog.error) as Error).message}<Button label="Try again" onClick={()=>{void documents.refetch();void catalog.refetch();}}/></div>;
  const kinds=catalog.data!.kinds;
  return <div className="sxt-documents" data-documents-step={year}>
    <aside className="sxt-document-list"><h2>Your documents</h2><Button variant="primary" label="+ Add a document" disabled={locked} onClick={()=>void add()}/><Button small label="Rough numbers…" disabled={locked} onClick={()=>{void guard.current().then((canLeave)=>{if(canLeave)void showDialog({title:'Rough numbers · plan in about 2 minutes',width:660,cancelValue:null,render:(close)=><RoughNumbersEditor year={year} people={people.data?.data} onDone={()=>close(null)}/>});});}}/>
      <Button small label="Bring in from SerieX Payroll…" disabled={locked} onClick={()=>void guard.current().then((canLeave)=>{if(canLeave)openWindow('bringIn',{year,app:'payroll'});})}/><nav aria-label="Your tax documents">{Object.entries(groups).map(([group,title])=>{
        const rows=list.filter((doc)=>kinds.find((kind)=>kind.kind===doc.kind)?.group===group);
        if(!rows.length)return null;
        return <div key={group}><div className="sxt-doc-row-group">{title}</div>{rows.map((doc)=>{const kind=kinds.find((kind)=>kind.kind===doc.kind);const question=result.data?.status.items.some((s)=>s.documentId===doc.id && s.kind==='question');return <button key={doc.id} className="sxt-doc-row" data-document-id={doc.id} data-status={doc.data.status} aria-current={doc.id===selectedDocument?.id} onClick={()=>{void guard.current().then((canLeave)=>{if(canLeave){setSelected(doc.id);setTrace(null);}});}}><strong>{kind?.form ?? doc.kind}</strong> {doc.label.replace(kind?.form ?? '', '').trim()}<small>{personOptions(people.data?.data).find((p)=>p.value===doc.owner)?.label ?? (doc.owner==='joint'?'Joint':doc.owner)} · {question?'Needs an answer':statusWords[doc.data.status] ?? 'Received'}{!kind?.neededToFile?' · Not needed to file':''}</small></button>;})}</div>;
      })}</nav>
      <p className="sxt-entry-help">{list.filter((doc)=>doc.data.status==='paper'||doc.data.status==='estimate').length} of {list.filter((doc)=>doc.data.status!=='notComing').length} entered<br/>{list.filter((doc)=>doc.data.status==='estimate').length} estimates · {list.filter((doc)=>doc.data.status==='expected').length} expected</p>
    </aside>
    {selectedDocument ? <DocumentEditor key={`${year}:${selectedDocument.id}`} year={year} doc={selectedDocument} info={kinds.find((kind)=>kind.kind===selectedDocument.kind)!} lists={catalog.data!.lists} people={people.data?.data} boxes={result.data?.boxes.filter((box)=>box.documentId===selectedDocument.id) ?? []} sources={result.data?.sources} activeLine={trace} onFocusField={(field)=>{const box=result.data?.boxes.find((b)=>b.documentId===selectedDocument.id&&b.field===field);if(box?.line)setTrace(result.data?.forms.find((f)=>f.id===box.form)?.lines.find((line)=>line.key===box.line)??null);}} onDeleted={()=>setSelected(null)} onAdd={()=>void add()} onCreated={setSelected} registerGuard={(fn)=>{guard.current=fn;}} disabled={locked} signedOff={signedOff} revealField={focus} lastYearBoxes={result.data?.lastYearDocs.find((d)=>d.documentId===selectedDocument.id)?.boxes} findings={result.data?.findings.filter((f)=>f.target?.documentId===selectedDocument.id)} businesses={bundle.data?.sections.business?.data?.businesses?.map((business)=>({value:business.id,label:business.name||business.description||'Business'}))}/>
    : <main className="sxt-entry-pane"><h2>Start with what you have</h2><p>Type in your W-2s, 1099s and other tax papers, or start with estimates before the papers arrive.</p><p>Expected documents count nothing until you enter the amounts. Estimates count now and can be replaced later.</p><Button variant="primary" label="Add your first document" onClick={add}/></main>}
    <FormPeek result={result.data} selectedLine={trace?.ref} onLine={(line)=>{void guard.current().then((canLeave)=>{if(!canLeave)return;setTrace(line);const source=line.trace.map((key)=>result.data?.sources[key]).find((s)=>s?.documentId);if(source?.documentId)setSelected(source.documentId);});}} year={year}/>
  </div>;
}

function AddDocument({year,kinds,people,onDone}:{year:number;kinds:KindInfo[];people?:People|null;onDone(id:number|null):void}) {
  const household=useRef(getHouseholdId()??undefined).current;
  const [search,setSearch]=useState('');const [kind,setKind]=useState<KindInfo|null>(null);const [owner,setOwner]=useState('taxpayer');const [label,setLabel]=useState('');const [status,setStatus]=useState('paper');const [busy,setBusy]=useState(false);const [error,setError]=useState('');
  const owners=personOptions(people).filter((p)=>kind?.owners.includes(p.value) || p.value!=='taxpayer'&&p.value!=='spouse'&&kind?.owners.includes('dependent'));
  if(kind?.owners.includes('joint') && people?.spouse)owners.push({value:'joint',label:'Joint'});
  const create=async()=>{setBusy(true);setError('');try{const body={...emptyRecord(kind!.fields),status,origin:'typed'};const doc=await createDocument(year,{kind:kind!.kind,label:label.trim()||kind!.form,owner,data:body as any},household);await invalidateAll();onDone(doc.id);}catch(e){setError((e as Error).message);}finally{setBusy(false);}};
  return <div className="sxt-add-document">{error&&<p className="sxt-error" role="alert">{error}</p>}{kind ? <div style={{padding:12}}><Button small variant="link" label="← Choose another document" onClick={()=>setKind(null)}/><h2>{kind.form}</h2><p>{kind.help}</p><Field label="A name to recognize this paper" htmlFor="sxt-add-label"><TextField id="sxt-add-label" value={label} placeholder="For example, your employer or bank" onChange={setLabel}/></Field><Field label="Whose is it?" htmlFor="sxt-add-owner"><Select id="sxt-add-owner" value={owner} options={owners} onChange={setOwner}/></Field><Field label="This is" htmlFor="sxt-add-status"><Select id="sxt-add-status" value={status} options={Object.entries(statusWords).map(([value,label])=>({value,label}))} onChange={setStatus}/></Field>{status==='expected'&&<p className="sxt-local-warning">{kind.arrives}. Expected documents count nothing yet.</p>}<div className="sxt-entry-toolbar"><Button variant="primary" busy={busy} label="Add document" onClick={()=>void create()}/><Button label="Cancel" onClick={()=>onDone(null)}/></div></div> : <><TextField aria-label="Search document types" autoFocus value={search} placeholder="Search W-2, 1099-DIV or plain words…" onChange={setSearch}/>{Object.entries(groups).map(([group,title])=>{const matching=kinds.filter((k)=>k.group===group&&`${k.form} ${k.title} ${k.plain}`.toLowerCase().replace(/[^a-z0-9 ]/g,'').includes(search.toLowerCase().replace(/[^a-z0-9 ]/g,'')));return matching.length?<div key={group}><h3>{title}</h3>{matching.map((item)=><button key={item.kind} className="sxt-add-row" onClick={()=>{setKind(item);const allowed=personOptions(people).filter((p)=>item.owners.includes(p.value)||!['taxpayer','spouse'].includes(p.value)&&item.owners.includes('dependent'));setOwner(allowed[0]?.value??'taxpayer');}}><strong>{item.form} · {item.plain}</strong><small>{item.kind==='notcovered'?'Not covered in this version':item.title}</small></button>)}</div>:null;})}<p>Not sure which one you have? The form's name is printed on the paper, often in a corner.</p></>}</div>;
}

function DocumentEditor({year,doc,info,lists,people,boxes,sources,activeLine,onFocusField,onDeleted,onAdd,onCreated,registerGuard,disabled,signedOff,revealField,lastYearBoxes,findings,businesses}:{year:number;doc:AnyTaxDocument;info:KindInfo;lists:Parameters<typeof CatalogEditor>[0]['lists'];people?:People|null;boxes:BoxDestination[];sources?:YearResult['sources'];activeLine:Line|null;onFocusField(path:string):void;onDeleted():void;onAdd():void;onCreated(id:number):void;registerGuard(fn:()=>Promise<boolean>):void;disabled?:boolean;signedOff?:boolean;revealField?:string;lastYearBoxes?:LastYearBox[];findings?:Finding[];businesses?:{value:string;label:string}[]}) {
  const draft=useEntryDraft({rev:doc.rev,value:{label:doc.label,owner:doc.owner,data:doc.data as EntryRecord}},async(value,rev,hid)=>saveDocument(year,doc.id,{rev,...value} as any,hid));
  useEffect(()=>{registerGuard(draft.beforeLeave);return()=>registerGuard(async()=>true);},[draft.beforeLeave]);
  const {value,update}=draft;
  const owners=personOptions(people).filter((p)=>info.owners.includes(p.value)||!['taxpayer','spouse'].includes(p.value)&&info.owners.includes('dependent'));
  if(info.owners.includes('joint')&&people?.spouse)owners.push({value:'joint',label:'Joint'});
  const remove=async()=>{if(!await confirmBox(`Delete ${value.label}? Its amounts will be removed from your return.`))return;try{await draft.flush();await deleteDocument(year,doc.id,draft.household);await invalidateAll();onDeleted();}catch(e){toast((e as Error).message,{kind:'error'});}};
  const duplicate=async()=>{try{await draft.flush();await createDocument(year,{kind:doc.kind,label:`${value.label} · copy`,owner:value.owner,data:value.data as any},draft.household);await invalidateAll();toast('Document duplicated. Check the amounts so the same income is not counted twice.');}catch(e){toast((e as Error).message,{kind:'error'});}};
  const another=async()=>{if(disabled)return;try{await draft.flush();const created=await createDocument(year,{kind:doc.kind,label:info.form,owner:value.owner,data:{...emptyRecord(info.fields),status:'paper',origin:'typed'} as any},draft.household);await invalidateAll();onCreated(created.id);}catch(e){toast((e as Error).message,{kind:'error'});}};
  useHotkeys({'alt+n':()=>void another()},[disabled,value,doc.id]);
  const highlighted=activeLine?.trace.map((key)=>sources?.[key]).filter((source)=>source?.documentId===doc.id).map((source)=>source?.field??'') ?? [];
  return <main className="sxt-entry-pane" data-document-editor={doc.id}>
    <h2>{info.form} · {info.title}</h2><p className="sxt-entry-subtitle">{value.data.origin==='payroll'?'Linked to SerieX Payroll':value.data.origin==='pdf'?'Read from a statement':'Typed by you'} · {boxes.length} amounts · {year}</p>
    {draft.error&&<p className="sxt-error" role="alert">{draft.error}</p>}
    {disabled&&<p className="sxt-local-warning">{signedOff?'Signed off for printing. Unlock for changes in Print and file.':'This year is filed and read-only. Reopen it in Print and file before making changes.'}</p>}
    <fieldset disabled={disabled} style={{border:0,padding:0,margin:0,minWidth:0}}>
    {value.data.status==='expected'&&<p className="sxt-local-warning">Expected · {info.arrives}. This document counts nothing yet. Choose “Received” when the paper arrives, or “Estimate” to count rough amounts.</p>}
    <div className="sxt-entry-metadata"><Field label="Document name" htmlFor={`doc-label-${doc.id}`}><TextField id={`doc-label-${doc.id}`} value={value.label} onChange={(label)=>update({...value,label})}/></Field><Field label="Whose is it?" htmlFor={`doc-owner-${doc.id}`}><Select id={`doc-owner-${doc.id}`} value={value.owner} options={owners} onChange={(owner)=>update({...value,owner})}/></Field><Field label="This is" htmlFor={`doc-status-${doc.id}`}><Select id={`doc-status-${doc.id}`} value={value.data.status} options={Object.entries(statusWords).map(([value,label])=>({value,label}))} onChange={(status)=>update({...value,data:{...value.data,status}})}/></Field>{value.owner==='joint'&&<Field label="Your share of a joint document (%)" hint="Used only when comparing separate returns; 0 means half each."><MoneyField value={value.data.taxpayerShare??0} onChange={(share)=>update({...value,data:{...value.data,taxpayerShare:share??0}})}/></Field>}</div>
    {doc.kind==='w2'&&value.data.sourceRef&&<div className="sxt-entry-toolbar"><span>Linked to SerieX Payroll</span><Button small label="Refresh linked amounts" onClick={()=>void draft.flush().then(async()=>{const changed=await api.for(draft.household!).post<import('@/api/engine').BringInResult>(`/y/${year}/bring-in/refresh`,{document:doc.id});await invalidateAll();toast(changed.words);}).catch((error)=>toast((error as Error).message,{kind:'error'}))}/></div>}
    {doc.kind==='w2'&&<div className="sxt-entry-toolbar"><Button small label="Estimate this W-2 from a pay stub…" onClick={()=>{void showDialog<FormW2|null>({title:'Estimate this W-2 from a pay stub',width:700,cancelValue:null,render:(close)=><PayStubEditor year={year} doc={doc} people={people} fields={info.fields} lists={lists} onDone={close}/>}).then((body)=>{if(body)update({...value,data:body});});}}/></div>}
    {['1099nec','1099misc','1099k'].includes(doc.kind)&&<div className="sxt-entry-toolbar"><Button small label="Set up a business in Details…" onClick={()=>void draft.beforeLeave().then((canLeave)=>{if(canLeave){openYear(year,'details');sessionStorage.setItem('sxt.pendingTarget',JSON.stringify({year,target:{kind:'topic',topic:'business'}}));setTimeout(()=>window.dispatchEvent(new CustomEvent('sxt:target',{detail:{year,target:{kind:'topic',topic:'business'}}})),150);}})}/></div>}
    <CatalogEditor fields={info.fields} lists={lists} people={people} value={value.data} onChange={(data)=>update({...value,data})} boxes={boxes} sourceFamilies={Object.fromEntries(Object.entries(sources??{}).map(([key,source])=>[key,source.family]))} refs={businesses} omit={['status','origin','sourceRef','taxpayerShare','payStub']} highlighted={highlighted} onFocusField={onFocusField} lastYearBoxes={lastYearBoxes} revealField={revealField} disabled={disabled}/>
    {boxes.some((box)=>box.why)&&<details><summary>Where these amounts go</summary>{boxes.map((box,i)=><p key={i} className="sxt-entry-help">{box.label}: {box.tag}{box.why?` · ${box.why}`:''}</p>)}</details>}
    <div className="sxt-entry-toolbar"><Button small label="Duplicate" onClick={()=>void duplicate()}/><Button small variant="danger" label="Delete document…" onClick={()=>void remove()}/></div>
    </fieldset>
    {findings?.filter((f)=>!f.decision).map((finding)=><div className="sxt-local-warning" key={finding.id} style={{marginTop:10}}><strong>{finding.title}</strong>{finding.why&&<p>{finding.why}</p>}</div>)}
    <div className="sxt-save-bar"><span role="status">{draft.status==='saving'?'Saving…':draft.status==='changed'?'Changes waiting to save…':draft.status==='error'?'Changes not saved':'Saved'}</span><div className="sxt-entry-toolbar"><Button label="Save changes" disabled={disabled||!draft.dirty} busy={draft.status==='saving'} onClick={()=>void draft.flush().catch(()=>{})}/><Button small label="Discard changes" disabled={disabled||!draft.dirty||draft.status==='saving'} onClick={()=>void confirmBox('Discard these unsaved changes?').then((yes)=>{if(yes)draft.discard();})}/><Button disabled={disabled} label={`Save and add another ${info.form.replace('Form ','')}`} onClick={()=>void another()}/></div></div>
  </main>;
}

function FormPeek({result,selectedLine,onLine,year}:{result?:YearResult;selectedLine?:string;onLine(line:Line):void;year:number}) {
  const [all,setAll]=useState(false);
  const form=result?.forms.find((form)=>form.id==='f1040');
  return <aside className="sxt-form-peek"><details open><summary>Form 1040 · {year}</summary><p className="sxt-entry-help">{form?.draft?'Internal Revenue Service draft · ':''}Your return</p>{result?.resultBox&&<p className={result.resultBox.state==='owe'?'sxt-owe':'sxt-refund'}><strong>{result.resultBox.headline}</strong></p>}{form?.lines.filter((line)=>all||line.value!==0).map((line)=><button type="button" key={line.ref} className="sxt-peek-line" aria-pressed={selectedLine===line.ref} data-family={line.family} onClick={()=>onLine(line)} title={line.explain.formula}><small>{line.number}</small><span>{line.label}</span><strong>{dollars(line.value)}</strong></button>)}{!form&&<p>Enter a document to see where its amounts go on the return.</p>}<Checkbox checked={all} label="Show all lines" onChange={setAll}/>{result&&<Button small variant="link" label={`${result.counts.open} findings for you · Review →`} onClick={()=>openYear(year,'return')}/>}</details></aside>;
}

function RoughNumbersEditor({year,people,onDone}:{year:number;people?:People|null;onDone():void}) {
  const household=useRef(getHouseholdId()!).current;
  const current=useRoughNumbers(year);const prior=useRoughNumbers(year,true);const [draft,setDraft]=useState<RoughNumbers|null>(null);const [error,setError]=useState('');const [busy,setBusy]=useState(false);
  const empty:RoughNumbers={wages:personOptions(people).filter((p)=>['taxpayer','spouse'].includes(p.value)).map((p)=>({person:p.value,amount:0})),withheld:0,interest:0,dividends:0,gains:0,retirement:0,socialSecurity:0,business:0,mortgage:0,taxes:0,cashGifts:0,estimated:0,from:'',detailsTaxes:0,detailsEstimated:0};
  const base=draft??current.data??empty; const value={...base,wages:empty.wages.map((person)=>base.wages.find((wage)=>wage.person===person.person)??person)};
  const labels:Partial<Record<keyof RoughNumbers,string>>={withheld:'Federal tax withheld for the year',interest:'Interest',dividends:'Dividends',gains:'Gains or losses from sales',retirement:'Retirement payouts',socialSecurity:'Social Security',business:'Business profit',mortgage:'Mortgage interest',taxes:'Property tax and state income tax',cashGifts:'Cash gifts to charity',estimated:'Estimated tax paid'};
  return <div className="sxt-entry-pane"><p>Use this year's pay stubs or last year's return. Each number becomes an estimate you can replace later.</p>{error&&<p role="alert" className="sxt-error">{error}</p>}{value.wages.map((wage,i)=><Field key={wage.person} label={`Wages for ${year} · ${personOptions(people).find((p)=>p.value===wage.person)?.label??wage.person}`}><NumberField decimals={0} nullable={false} value={wage.amount} onChange={(next)=>setDraft({...value,wages:value.wages.map((old,j)=>i===j?{...old,amount:next??0}:old)})}/></Field>)}{Object.entries(labels).map(([key,label])=><Field key={key} label={label}><NumberField decimals={0} nullable={false} value={value[key as keyof RoughNumbers] as number} onChange={(next)=>setDraft({...value,[key]:next??0})}/></Field>)}{(value.detailsTaxes>0||value.detailsEstimated>0)&&<p className="sxt-local-warning">Details already holds {dollars(value.detailsTaxes)} in state and local taxes and {dollars(value.detailsEstimated)} in estimated payments. Do not enter the same amounts again.</p>}<div className="sxt-entry-toolbar"><Button label="Use last year's numbers" disabled={!prior.data} onClick={()=>prior.data&&setDraft(prior.data)}/><Button variant="primary" busy={busy} label="See my estimate →" onClick={async()=>{setBusy(true);try{const saved=await api.for(household).post<import('@/api/engine').RoughResult>(`/y/${year}/rough-numbers`,value);await invalidateAll();for(const note of saved.notes)toast(note,{kind:'warning'});onDone();}catch(e){setError((e as Error).message);}finally{setBusy(false);}}}/><Button label="Cancel" onClick={onDone}/></div></div>;
}

function PayStubEditor({year,doc,people,fields,lists,onDone}:{year:number;doc:AnyTaxDocument;people?:People|null;fields:KindInfo['fields'];lists:Parameters<typeof CatalogEditor>[0]['lists'];onDone(value:FormW2|null):void}) {
  const stubFields=fields.find((field)=>field.key==='payStub')?.fields??[];
  const household=useRef(getHouseholdId()!).current;
  const [stub,setStub]=useState<EntryRecord>((doc.data as FormW2).payStub??emptyRecord(stubFields));const [plan,setPlan]=useState('401k');const [projection,setProjection]=useState<PayStubEstimate|null>(null);const [error,setError]=useState('');const [busy,setBusy]=useState(false);
  return <div className="sxt-entry-pane"><p>Use your most recent pay stub. SerieX projects it to December 31. The take-home pay and paychecks left also set what your paychecks can carry in Plan.</p>{error&&<p role="alert" className="sxt-error">{error}</p>}<Field label="Workplace retirement plan"><Select value={plan} options={[{value:'401k',label:'401(k)'},{value:'403b',label:'403(b)'},{value:'457b',label:'457(b)'}]} onChange={setPlan}/></Field><CatalogEditor fields={stubFields} value={stub} onChange={(next)=>{setStub(next);setProjection(null);}} lists={lists} people={people}/><div className="sxt-entry-toolbar"><Button busy={busy} label="Figure this estimate" onClick={async()=>{setBusy(true);try{setProjection(await api.for(household).post<PayStubEstimate>(`/y/${year}/paystub-estimate`,{person:doc.owner,document:doc.id,stub:stub as PayStub,retirementPlan:plan,floor:0}));setError('');}catch(e){setError((e as Error).message);}finally{setBusy(false);}}}/></div>{projection&&<div className="sxt-deduction-meter"><p>{projection.leftWords}</p><p>{projection.w2Words}</p><p>{projection.carryWords}</p>{projection.notes.map((note,i)=><p key={i}>{note}</p>)}</div>}<div className="sxt-entry-toolbar"><Button variant="primary" label="Use this estimate" disabled={!projection} onClick={()=>projection&&onDone(projection.body)}/><Button label="Cancel" onClick={()=>onDone(null)}/></div></div>;
}
