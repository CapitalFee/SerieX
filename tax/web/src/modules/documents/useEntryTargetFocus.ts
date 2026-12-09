import { useEffect } from 'react';

/** Keep a finding's focus target until async catalog/data rendering makes it available. */
export function useEntryTargetFocus(year:number,scope:'documents'|'details',field:string,sequence:number) {
  useEffect(()=>{
    if(!field)return;
    let observer:MutationObserver;
    const find=()=>{
      const root=document.querySelector(`[data-${scope}-step="${year}"]`);
      const nodes=Array.from(root?.querySelectorAll<HTMLElement>('[data-entry-field]')??[]);
      const input=nodes.find((node)=>node.dataset.entryField===field||node.dataset.entryField?.endsWith('.'+field))
        ??nodes.find((node)=>node.dataset.entryField?.startsWith(field+'.'));
      if(!input)return false;
      input.focus();input.scrollIntoView({block:'center'});return true;
    };
    if(find())return;
    observer=new MutationObserver(()=>{if(find())observer.disconnect();});
    observer.observe(document.body,{childList:true,subtree:true});
    return()=>observer.disconnect();
  },[year,scope,field,sequence]);
}
