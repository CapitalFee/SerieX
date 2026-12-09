import { useEffect, useRef, useState } from 'react';
import type { People, Review, SectionInfo, YearCatalog, YearSectionName } from '@/api/model';
import type { Target, YearResult } from '@/api/engine';
import type { Section } from '@/api/types';
import { api } from '@/api/client';
import { invalidateAll, saveSection, useHouseholdSection, useSection, useYearBundle, useYearCatalog } from '@/api/hooks';
import { useYearResult } from '@/api/engineHooks';
import { Button, Spinner, confirmBox, showDialog, toast } from '@/components';
import { openWindow } from '@/windows/windowStore';
import { CatalogEditor, emptyRecord, type EntryRecord } from '@/modules/documents/CatalogEditor';
import { useEntryDraft } from '@/modules/documents/useEntryDraft';
import '@/modules/documents/documents.css';
import { useEntryTargetFocus } from '@/modules/documents/useEntryTargetFocus';

const titles:Record<string,string>={profile:'People, filing status and questions on the form',income:'Tips, overtime and other income',adjustments:'Retirement, educator costs and car loans',itemized:'Medical costs, taxes and home interest',charity:'Gifts to charity',business:'Self-employment',estimates:'Estimated payments',hsa:'Health savings accounts',ira:'Individual retirement accounts',education:'Education',childcare:'Child and dependent care',prior:'Last year in 8 numbers',planning:'Planning details'};
const questions:Record<string,string>={income:'Did you have income that was not on a tax form?',adjustments:'Did you pay educator costs, contribute to a self-employed retirement plan or have other amounts that lower income?',itemized:'Did you pay medical costs, taxes or home interest that were not on a tax form?',charity:'Did you give money or things to charity this year?',business:'Did you work for yourself, as a business?',estimates:'Did you make estimated tax payments or apply last year’s refund to this year?',hsa:'Did you have a health savings account this year?',ira:'Did you contribute to an individual retirement account or have after-tax money in one?',education:'Did you or someone who depends on you have college expenses?',childcare:'Did you pay for care so you could work or look for work?',prior:'Do you have last year’s return or amounts carried into this year?',planning:'Do you want to enter facts that help you try tax strategies?'};
const topicAliases:Record<string,string>={people:'profile',questions:'profile',filingStatus:'profile',deduction:'profile',refund:'profile',retirement:'ira',retirementHealth:'ira',health:'hsa',payments:'estimates',medical:'itemized',taxes:'itemized',stateLocalTaxes:'itemized',mortgage:'itemized',educator:'adjustments',carLoan:'adjustments',carLoans:'adjustments',selfEmployment:'business',selfEmployed:'business',lastYear:'prior',jointItems:'profile',choices:'profile',tipsOvertime:'income',otherIncome:'income',childCare:'childcare'};
const money=(amount:number)=>amount.toLocaleString('en-US',{style:'currency',currency:'USD',maximumFractionDigits:0});

export default function DetailsStep({year}:{year:number}) {
  const catalog=useYearCatalog(year);const people=useHouseholdSection('people');const result=useYearResult(year);const review=useSection(year,'review');
  const [topic,setTopic]=useState<YearSectionName>('profile');const [focus,setFocus]=useState('');const [focusSequence,setFocusSequence]=useState(0);
  useEntryTargetFocus(year,'details',focus,focusSequence);
  const guard=useRef<()=>Promise<boolean>>(async()=>true);
  useEffect(()=>{
    const receive=async(event:Event)=>{const detail=(event as CustomEvent<{year:number;target:Target}>).detail;if(detail.year!==year||!await guard.current())return;const fieldSection=detail.target.field?.split('.')[0];const next=fieldSection&&Object.keys(titles).includes(fieldSection)?fieldSection:topicAliases[detail.target.topic??'']??detail.target.topic;if(next&&Object.keys(titles).includes(next))setTopic(next as YearSectionName);if(detail.target.field){setFocus(detail.target.field);setFocusSequence((n)=>n+1);}};
    window.addEventListener('sxt:target',receive);
    try{const pending=sessionStorage.getItem('sxt.pendingTarget');if(pending){const detail=JSON.parse(pending);if(detail.year===year&&detail.target?.topic){receive(new CustomEvent('sxt:target',{detail}));sessionStorage.removeItem('sxt.pendingTarget');}}}catch{}
    return()=>window.removeEventListener('sxt:target',receive);
  },[year]);
  if(catalog.isLoading)return <Spinner center label="Loading Details…"/>;
  if(catalog.error)return <div className="sxt-error" role="alert">{(catalog.error as Error).message}<Button label="Try again" onClick={()=>void catalog.refetch()}/></div>;
  const sections=catalog.data!.sections.filter((section)=>section.level==='year'&&!['review','print'].includes(section.name));
  const selected=sections.find((section)=>section.name===topic)??sections[0];
  const mark=review.data?.data?.topics??{};
  const statusLabel=(name:string)=>mark[name]==='done'?'✓ Done':mark[name]==='notApplicable'?'– Doesn’t apply':'○ Not started';
  return <div className="sxt-details" data-details-step={year}>
    <aside className="sxt-topic-list"><h2>Topics</h2><Button small variant="link" label="People and dependents…" onClick={()=>openWindow('people')}/><nav aria-label="Details topics">{sections.map((section)=><button key={section.name} aria-current={section.name===selected.name} data-topic={section.name} onClick={()=>{void guard.current().then((canLeave)=>{if(canLeave)setTopic(section.name as YearSectionName);});}}><strong>{titles[section.name]??section.title}</strong><small style={{display:'block',color:'#64748b',marginTop:4}}>{statusLabel(section.name)}</small></button>)}</nav></aside>
    <TopicEditor key={`${year}:${selected.name}`} year={year} info={selected} catalog={catalog.data!} people={people.data?.data} revealField={focus} disabled={!!result.data?.filed||!!review.data?.data?.signOff} registerGuard={(fn)=>{guard.current=fn;}} onNext={()=>{const index=sections.findIndex((section)=>section.name===selected.name);setTopic((sections[index+1]??sections[0]).name as YearSectionName);}}/>
    <NumbersPane result={result.data}/>
  </div>;
}

function TopicEditor({year,info,catalog,people,revealField,disabled,registerGuard,onNext}:{year:number;info:SectionInfo;catalog:YearCatalog;people?:People|null;revealField?:string;disabled?:boolean;registerGuard(fn:()=>Promise<boolean>):void;onNext():void}) {
  const section=useSection(year,info.name as YearSectionName);const bundle=useYearBundle(year);
  if(section.isLoading)return <main className="sxt-entry-pane"><Spinner center label="Loading this topic…"/></main>;
  if(section.error)return <main className="sxt-entry-pane"><p className="sxt-error" role="alert">{(section.error as Error).message}</p><Button label="Try again" onClick={()=>void section.refetch()}/></main>;
  return <TopicForm key={info.name} year={year} info={info} catalog={catalog} people={people} revealField={revealField} disabled={disabled} registerGuard={registerGuard} initial={{rev:section.data?.rev??0,value:(section.data?.data??emptyRecord(info.fields)) as EntryRecord}} refs={[
    ...(bundle.data?.sections.business?.data?.businesses??[]).map((business)=>({value:business.id,label:business.name||'Business'})),
  ]} onNext={onNext}/>;
}

function TopicForm({year,info,catalog,people,initial,refs,revealField,disabled,registerGuard,onNext}:{year:number;info:SectionInfo;catalog:YearCatalog;people?:People|null;initial:{rev:number;value:EntryRecord};refs:{value:string;label:string}[];revealField?:string;disabled?:boolean;registerGuard(fn:()=>Promise<boolean>):void;onNext():void}) {
  const draft=useEntryDraft(initial,async(value,rev,hid)=>saveSection(year,info.name as YearSectionName,rev,value as any,hid));const review=useSection(year,'review');
  useEffect(()=>{registerGuard(draft.beforeLeave);return()=>registerGuard(async()=>true);},[draft.beforeLeave]);
  const [markError,setMarkError]=useState('');const [markBusy,setMarkBusy]=useState(false);
  const status=review.data?.data?.topics?.[info.name]??'open';
  const mark=async(next:'open'|'done'|'notApplicable')=>{
    setMarkBusy(true);setMarkError('');
    try {
      await draft.flush();
      if(next==='notApplicable' && Object.values(draft.value).some((v)=>v!==null&&v!==0&&v!==''&&v!==false&&(Array.isArray(v)?v.length>0:typeof v==='object'?Object.values(v).some(Boolean):true))) {
        if(!await confirmBox('This topic already has amounts or answers. Marking it “Doesn’t apply” keeps them on your return. Clear any amounts that should not count before continuing. Mark it anyway?'))return;
      }
      const latest=await api.for(draft.household!).get<Section<Review>>(`/y/${year}/sections/review`);
      await saveSection(year,'review',latest.rev,{...latest.data,topics:{...(latest.data?.topics??{}),[info.name]:next},findings:latest.data?.findings??{}},draft.household);
      await invalidateAll();
      if(next==='done')onNext();
    }catch(e){setMarkError((e as Error).message);}finally{setMarkBusy(false);}
  };
  const omitted=info.name==='planning'?['chosenPlan','stepsDone']:[];
  return <main className="sxt-entry-pane" data-topic-editor={info.name}><h2>{titles[info.name]??info.title}</h2><p className="sxt-entry-subtitle">{info.help}</p>
    {(draft.error||markError)&&<p className="sxt-error" role="alert">{draft.error||markError}</p>}
    {info.name==='planning'&&<p className="sxt-deduction-meter">Used only by Plan. These facts never change your return themselves.</p>}
    {disabled&&<p className="sxt-local-warning">{review.data?.data?.signOff?'Signed off for printing. Unlock for changes in Print and file.':'This year is filed and read-only. Reopen it in Print and file before making changes.'}</p>}
    {questions[info.name]&&<div className="sxt-entry-metadata" style={{display:'block'}}><p><strong>{questions[info.name]?.replace('this year',String(year))}</strong></p><div className="sxt-entry-toolbar"><Button small label="Yes" disabled={disabled} aria-pressed={status!=='notApplicable'} onClick={()=>void mark('open')}/><Button small label="No · doesn’t apply" disabled={disabled} aria-pressed={status==='notApplicable'} onClick={()=>void mark('notApplicable')}/></div>{status==='notApplicable'&&<p className="sxt-entry-help">Marked “Doesn’t apply”. You can still enter or review amounts below.</p>}</div>}
    {info.name==='profile'&&<Button small label="Edit people and dependents…" onClick={()=>openWindow('people')}/>}
    {info.name==='childcare'&&<p className="sxt-local-warning">Enter a care center's employer identification number here. A provider who is a person has their Social Security number entered only when printing a final copy.</p>}
    {info.name==='prior'&&<p className="sxt-local-warning">Use last year's filed return. When the full return is in this household, SerieX also carries forward its calculated amounts. Loss carryovers are entered as zero or a negative amount.</p>}
    {info.name==='business'&&<Button small label="Bring in profit from SerieX Books…" disabled={disabled} onClick={()=>void draft.beforeLeave().then((canLeave)=>{if(canLeave)openWindow('bringIn',{year,app:'books'});})}/>}
    <CatalogEditor fields={info.fields} value={draft.value} onChange={draft.update} lists={catalog.lists} people={people} refs={refs} path={info.name} onRefreshSource={(business)=>void draft.flush().then(async()=>{const changed=await api.for(draft.household!).post<import('@/api/engine').BringInResult>(`/y/${year}/bring-in/refresh`,{business});await invalidateAll();toast(changed.words);}).catch((error)=>toast((error as Error).message,{kind:'error'}))} revealField={revealField} disabled={disabled} omit={omitted}/>
    <div className="sxt-save-bar"><span role="status">{draft.status==='saving'?'Saving…':draft.status==='error'?'Changes not saved':draft.status==='changed'?'Changes waiting to save…':'Saved'}</span><div className="sxt-entry-toolbar"><Button label="Save changes" busy={draft.status==='saving'} disabled={disabled||!draft.dirty} onClick={()=>void draft.flush().catch(()=>{})}/><Button small label="Discard changes" disabled={disabled||!draft.dirty||draft.status==='saving'} onClick={()=>void confirmBox('Discard these unsaved changes?').then((yes)=>{if(yes)draft.discard();})}/><Button variant="primary" disabled={disabled} busy={markBusy} label="Mark done · Next topic →" onClick={()=>void mark('done')}/></div></div>
  </main>;
}

function NumbersPane({result}:{result?:YearResult}) {
  return <aside className="sxt-numbers-pane"><h2>Your numbers</h2>{result?.numbers.map((group)=><div key={group.id}><h3>{group.title}</h3>{group.rows.map((row,i)=><div key={i} className="sxt-number-row"><span>{row.question?'Needs an answer · ':''}{row.label}{row.estimate?' · Estimate':''}{row.note&&<small style={{display:'block',color:'#64748b'}}>{row.note}</small>}</span><strong>{money(row.amount)}</strong></div>)}</div>)}{result?.meter&&<p className="sxt-deduction-meter">{result.meter.words}</p>}<Button variant="link" label="Summary of every amount…" disabled={!result} onClick={()=>{void showDialog({title:'Summary of every amount',width:900,cancelValue:null,render:(close)=><div className="sxt-entry-pane" style={{maxHeight:'70vh',overflow:'auto'}}>{result?.workpaper.groups.map((group)=><section key={group.id}><h3>{group.title}</h3><table className="sxt-workpaper-table"><thead><tr><th>Amount</th><th>Source</th><th>Dollars</th><th>Return line</th></tr></thead><tbody>{group.rows.map((row,i)=><tr key={i}><td>{row.label}</td><td>{row.source}{row.estimate?' · Estimate':''}</td><td>{(row.cents/100).toLocaleString('en-US',{minimumFractionDigits:2,maximumFractionDigits:2})}</td><td>{row.tag}{!row.used&&row.why?<small style={{display:'block'}}>{row.why}</small>:null}</td></tr>)}</tbody></table></section>)}<p className={result?.workpaper.tiesOut?'sxt-deduction-meter':'sxt-local-warning'}>{result?.workpaper.words}</p>{result?.workpaper.tieOut.filter((tie)=>!tie.ok).map((tie)=><p key={tie.line}>{tie.words}</p>)}<Button label="Close" onClick={()=>close(null)}/></div>});}}/></aside>;
}
