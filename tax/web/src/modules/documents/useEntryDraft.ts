import { useCallback, useEffect, useRef, useState } from 'react';
import { invalidateAll } from '@/api/hooks';
import { getHouseholdId } from '@/api/client';
import { toast } from '@/components';
import { useOptionalWindow } from '@/windows/WindowContext';

/** Save revisions in order and coalesce edits made while a write is in flight. */
export function useEntryDraft<T>(source: { rev: number; value: T }, save: (value: T, rev: number, household: string | undefined) => Promise<{rev:number}>) {
  const win=useOptionalWindow();
  const household=useRef(getHouseholdId() ?? undefined);
  const [value,setValue] = useState(source.value);
  const [version,setVersion] = useState(0);
  const [status,setStatus] = useState<'saved'|'changed'|'saving'|'error'>('saved');
  const [error,setError] = useState('');
  const current = useRef({value:source.value, base:JSON.stringify(source.value), rev:source.rev, dirty:false, save});
  const latestSource=useRef(source);latestSource.current=source;
  const running = useRef<Promise<void>|null>(null);
  const mounted = useRef(true);
  current.current.save=save;
  useEffect(() => {
    if(!current.current.dirty && !running.current && source.rev > current.current.rev) {
      current.current.value=source.value;current.current.base=JSON.stringify(source.value);current.current.rev=source.rev;
      setValue(source.value);
    }
  },[source.rev, source.value]);
  const update = useCallback((next:T) => {
    current.current.value=next;current.current.dirty=JSON.stringify(next)!==current.current.base;
    setValue(next);setVersion((v)=>v+1);setStatus(current.current.dirty?'changed':'saved');setError('');
  },[]);
  const flush = useCallback(async () => {
    if(running.current) return running.current;
    const write = async() => {
      let wrote=false;
      try {
        while(current.current.dirty) {
          if(mounted.current) setStatus('saving');
          const sent=current.current.value;
          const result=await current.current.save(sent,current.current.rev,household.current);
          wrote=true;
          current.current.rev=result.rev;current.current.base=JSON.stringify(sent);
          current.current.dirty=JSON.stringify(current.current.value)!==current.current.base;
        }
        if(mounted.current) {setStatus('saved');setError('');}
        if(wrote&&getHouseholdId()===household.current)await invalidateAll();
      } catch(e) {
        const message=(e as Error).message || 'This change could not be saved. Please try again.';
        if(mounted.current) {setError(message);setStatus('error');}
        else toast(message,{kind:'error'});
        if(getHouseholdId()===household.current)void invalidateAll();
        throw e;
      }
    };
    const pending=write();running.current=pending;
    try { await pending; } finally {running.current=null;}
  },[]);
  const beforeLeave=useCallback(async()=>{try{await flush();return true;}catch{return false;}},[flush]);
  const discard=useCallback(()=>{
    if(running.current)return;
    const latest=latestSource.current;
    const restored=latest.rev>=current.current.rev?latest.value:JSON.parse(current.current.base) as T;
    if(latest.rev>=current.current.rev)current.current.rev=latest.rev;
    current.current.value=restored;current.current.base=JSON.stringify(restored);current.current.dirty=false;
    setValue(restored);setStatus('saved');setError('');setVersion((v)=>v+1);
  },[]);
  useEffect(()=>{win?.setDirty(current.current.dirty);},[status,version,win?.id]);
  useEffect(()=>{win?.setBeforeClose(beforeLeave);return()=>{win?.setBeforeClose(null);win?.setDirty(false);};},[win?.id,beforeLeave]);
  useEffect(() => {
    if(!current.current.dirty) return;
    const timer=setTimeout(()=>{void flush().catch(()=>{});},650);
    return ()=>clearTimeout(timer);
  },[version,flush]);
  useEffect(() => {
    mounted.current=true;
    const before=(event:BeforeUnloadEvent)=>{if(current.current.dirty){event.preventDefault();event.returnValue='';}};
    window.addEventListener('beforeunload',before);
    return ()=>{mounted.current=false;window.removeEventListener('beforeunload',before);if(current.current.dirty)void flush().catch(()=>{});};
  },[flush]);
  return {value,update,flush,discard,status,error,beforeLeave,household:household.current,dirty:current.current.dirty};
}
