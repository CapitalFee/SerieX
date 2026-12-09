// The server's catalog is the entry contract. Only input formatting happens here;
// destinations, tax totals and explanations always come from the result engine.
import { useId, useState } from 'react';
import type { CatalogChoice, CatalogField, People } from '@/api/model';
import type { BoxDestination, LastYearBox } from '@/api/engine';
import { Button, Checkbox, Field, MoneyField, NumberField, Select, TextArea, TextField } from '@/components';
import { newEntryId } from '@/util/entryId';
import './documents.css';

export type EntryRecord = Record<string, any>;
export interface PersonOption { value: string; label: string }
export function personOptions(people?: People | null): PersonOption[] {
  const out = [{ value: 'taxpayer', label: people?.taxpayer?.firstName || 'You' }];
  if (people?.spouse) out.push({ value: 'spouse', label: people.spouse.firstName || 'Spouse' });
  for (const person of people?.dependents ?? []) out.push({ value: person.id, label: [person.firstName, person.lastName].filter(Boolean).join(' ') || 'Dependent' });
  return out;
}

export function emptyRecord(fields: CatalogField[] = []): EntryRecord {
  return Object.fromEntries(fields.map((field) => [field.key, emptyValue(field)]));
}
function emptyValue(field: CatalogField): any {
  if (field.type === 'id') return newEntryId();
  if (['money', 'loss', 'count', 'months', 'year', 'percent'].includes(field.type)) return 0;
  if (field.type === 'check') return false;
  if (['object', 'raw', 'yesno'].includes(field.type)) return null;
  if (['rows', 'codes', 'choices', 'ttoc'].includes(field.type)) return [];
  if (field.type === 'coverage') return Array(12).fill('none');
  if (field.type === 'map') return {};
  return '';
}
const hasValue = (v: any): boolean => Array.isArray(v) ? v.some(hasValue) : v !== null && typeof v === 'object' ? Object.values(v).some(hasValue) : v !== '' && v !== 0 && v !== false && v !== null && v !== undefined;

export interface CatalogEditorProps {
  fields: CatalogField[];
  value: EntryRecord;
  onChange: (value: EntryRecord) => void;
  lists: Record<string, CatalogChoice[]>;
  people?: People | null;
  refs?: PersonOption[];
  path?: string;
  boxes?: BoxDestination[];
  sourceFamilies?: Record<string, string>;
  lastYearBoxes?: LastYearBox[];
  revealField?: string;
  onFocusField?: (path: string) => void;
  highlighted?: string[];
  omit?: string[];
  disabled?: boolean;
  onRefreshSource?: (business: string) => void;
}

export function CatalogEditor(props: CatalogEditorProps) {
  const [more, setMore] = useState(false);
  const fields = props.fields.filter((field) => field.key!=='sourceRef' && !props.omit?.includes(field.key) && !['id', 'raw', 'time'].includes(field.type));
  const hidden = fields.filter((field) => field.more && !hasValue(props.value?.[field.key]));
  return <div className="sxt-catalog-fields">
    {fields.filter((field) => more || !hidden.includes(field) || props.revealField?.includes(field.key)).map((field) => <CatalogControl key={field.key} {...props} field={field} />)}
    {hidden.length > 0 && <Button small variant="link" label={more ? 'Show fewer boxes' : `Show ${hidden.length} more boxes`} onClick={() => setMore(!more)} />}
  </div>;
}

function CatalogControl(props: CatalogEditorProps & { field: CatalogField }) {
  const { field, value = {}, onChange, lists, people, refs, disabled } = props;
  const id = useId();
  const path = props.path ? `${props.path}.${field.key}` : field.key;
  const current = value?.[field.key];
  const change = (next: any) => onChange({ ...value, [field.key]: next });
  const choices = (field.list ? lists[field.list] : []) ?? [];
  const label = `${field.box ? field.box + ' · ' : ''}${field.label}`;
  const boxes = (props.boxes ?? []).filter((box) => box.field === path || box.field === path.replace(/\.([0-9]+)\./g, '[$1].'));
  const trace = boxes[0];
  const lastYear = props.lastYearBoxes?.find((box) => box.thisField === path);
  const family = trace?.src ? props.sourceFamilies?.[trace.src] : undefined;
  const childProps = { ...props, path, omit: undefined };
  if (field.type === 'object') return <fieldset className="sxt-catalog-group" disabled={disabled}>
    <legend>{label}</legend><p className="sxt-entry-help">{field.help}</p>
    {current || props.revealField?.startsWith(path + '.') || props.revealField===path ? <><CatalogEditor {...childProps} fields={field.fields ?? []} value={current ?? {}} onChange={change} />
      <Button small variant="link" label="Clear this section" onClick={() => change(null)} /></> :
      <Button small label={`Add ${field.label.toLowerCase()}`} onClick={() => change(emptyRecord(field.fields))} />}
  </fieldset>;
  if (field.type === 'rows') {
    const rows: EntryRecord[] = Array.isArray(current) ? current : [];
    return <fieldset className="sxt-catalog-group" disabled={disabled}>
      <legend>{label} <small>({rows.length})</small></legend><p className="sxt-entry-help">{field.help}</p>
      {field.key === 'sales' && <SalesImport fields={field.fields ?? []} lists={lists} onImport={(imported) => change([...rows, ...imported])} max={(field.max ?? 10000) - rows.length} />}
      {rows.map((row, i) => <div className="sxt-entry-row" key={row.id || i}>
        <div className="sxt-entry-row-heading"><b>{field.key === 'sales' ? 'Sale' : 'Entry'} {i + 1}{row.description ? ` · ${row.description}` : ''}</b>
          <Button small variant="link" label={`Remove entry ${i + 1}`} onClick={() => change(rows.filter((_, j) => i !== j))} /></div>
        {field.key==='businesses'&&row.sourceRef&&<div className="sxt-entry-toolbar"><span>Linked to SerieX Books</span>{props.onRefreshSource&&<Button small label="Refresh linked profit" onClick={()=>props.onRefreshSource?.(row.id)}/>}</div>}
        <CatalogEditor {...childProps} path={`${path}.${i}`} fields={field.fields ?? []} value={row} onChange={(next) => change(rows.map((old, j) => i === j ? next : old))} />
      </div>)}
      <Button small label={`+ Add ${field.key === 'sales' ? 'a sale or category total' : 'an entry'}`} disabled={rows.length >= (field.max ?? Infinity)} onClick={() => change([...rows, emptyRecord(field.fields)])} />
      {rows.length >= (field.max ?? Infinity) && <p>The most this section can hold is {field.max} entries.</p>}
    </fieldset>;
  }
  if (field.type === 'map') return null; // Review marks and other application records have their own controls.
  if (field.type === 'coverage') {
    const months = ['January','February','March','April','May','June','July','August','September','October','November','December'];
    const coverage: string[] = Array.isArray(current) && current.length === 12 ? current : Array(12).fill('none');
    return <fieldset className="sxt-catalog-group"><legend>{label}</legend><p>{field.help}</p>
      <Select aria-label={`${label} for all months`} value="" options={[{value:'',label:'Set all months…'},...choices]} onChange={(next) => next && change(Array(12).fill(next))} disabled={disabled} />
      <div className="sxt-coverage-grid">{months.map((month, i) => <Field key={month} label={month} htmlFor={`${id}-${i}`}><Select id={`${id}-${i}`} value={coverage[i]} options={choices} disabled={disabled} onChange={(next) => change(coverage.map((old,j) => j===i ? next : old))} /></Field>)}</div>
    </fieldset>;
  }
  if (field.type === 'choices' || field.type === 'codes') {
    const selected: string[] = Array.isArray(current) ? current : [];
    return <fieldset className="sxt-catalog-group"><legend>{label}</legend><p className="sxt-entry-help">{field.help}</p><div className="sxt-check-choices">
      {choices.map((choice) => <Checkbox key={choice.value} label={`${choice.value && field.type === 'codes' ? choice.value + ' · ' : ''}${choice.label}`} title={choice.help} checked={selected.includes(choice.value)} disabled={disabled || !selected.includes(choice.value) && selected.length >= (field.max ?? Infinity)} onChange={(on) => change(on ? [...selected, choice.value] : selected.filter((s) => s !== choice.value))} />)}
    </div></fieldset>;
  }
  let control;
  const common = { id, name: path, disabled, 'data-entry-field': path, onFocus: () => props.onFocusField?.(path) };
  switch (field.type) {
    case 'money': case 'loss': control = <MoneyField {...common} value={(Number(current) || 0)/100} blankZero onChange={(next) => change(Math.round((next ?? 0)*100))} />; break;
    case 'count': case 'months': case 'year': case 'percent': control = <NumberField {...common} value={Number(current) || 0} blankZero nullable={false} decimals={field.type === 'percent' ? 2 : 0} onChange={(next) => change(next ?? 0)} />; break;
    case 'check': control = <Checkbox {...common} checked={!!current} label={label} onChange={change} />; break;
    case 'yesno': control = <Select {...common} value={current === true ? 'yes' : current === false ? 'no' : ''} options={[{value:'', label:'Not answered yet'},{value:'yes',label:'Yes'},{value:'no',label:'No'}]} onChange={(next) => change(next === '' ? null : next === 'yes')} />; break;
    case 'choice': case 'code': control = <Select {...common} value={current ?? ''} options={[{value:'',label:'Choose…'},...choices.map((choice) => ({value:choice.value,label:`${field.type==='code' ? choice.value+' · ' : ''}${choice.label}`}))]} onChange={change} />; break;
    case 'person': control = <Select {...common} value={current ?? ''} options={[{value:'',label:'Choose a person…'},...personOptions(people)]} onChange={change} />; break;
    case 'ref': control = <Select {...common} value={current ?? ''} options={[{value:'',label:field.key==='businessId'?'Choose a business from Details…':'Choose…'},...(refs??[])]} onChange={change} />; break;
    case 'note': control = <TextArea {...common} value={current} rows={3} maxLength={field.max} onChange={change} />; break;
    case 'date': control = <input {...common} className="sx-input" type="date" value={current ?? ''} onChange={(e) => change(e.target.value)} />; break;
    case 'ttoc': control = <TextField {...common} value={(current ?? []).join(', ')} placeholder="For example 101, 102" onChange={(next) => change(next.split(/[,; ]+/).filter(Boolean))} />; break;
    default: control = <TextField {...common} value={current ?? ''} maxLength={field.max} placeholder={field.type==='saleDate' ? 'YYYY-MM-DD, various or inherited' : field.type==='ein' ? '12-3456789' : undefined} onChange={(next) => change(field.type === 'state' ? next.toUpperCase() : next)} />;
  }
  return <div className={`sxt-entry-field${family ? ` sxt-family-${family}` : ''}${props.highlighted?.includes(path) ? ' sxt-trace-active' : ''}`} data-field-path={path} onKeyDown={(event)=>{if(lastYear && event.ctrlKey && event.key==="'"){event.preventDefault();change(lastYear.cents);}}}>
    <Field label={field.type === 'check' ? undefined : label} htmlFor={id} hint={field.help}>
      {control}
      {boxes.map((box, i) => <span className={`sxt-box-tag${box.used ? '' : ' sxt-muted'}`} key={i} title={box.why}>{box.tag}{!box.used && box.why ? ` · ${box.why}` : ''}</span>)}
      {lastYear&&<span className="sxt-box-tag">{lastYear.words} <Button small variant="link" label="Use" title="Use last year's amount (Ctrl+apostrophe)" disabled={disabled} onClick={()=>change(lastYear.cents)}/></span>}
    </Field>
  </div>;
}

/** Import parses entry data only. The server checks totals and figures every gain. */
function SalesImport({ fields, lists, onImport, max }: { fields: CatalogField[]; lists: Record<string,CatalogChoice[]>; onImport(rows: EntryRecord[]): void; max: number }) {
  const [text, setText] = useState('');
  const [error, setError] = useState('');
  const [open, setOpen] = useState(false);
  const parse = () => {
    try {
      const cells = parseDelimited(text);
      if (cells.length < 2) throw new Error('Include the column headings and at least one sale.');
      const aliases: Record<string,string> = {description:'description', dateacquired:'dateAcquired', datebought:'dateAcquired', datesold:'dateSold', proceeds:'proceeds', cost:'costBasis', costbasis:'costBasis', washsale:'washSaleLossDisallowed', washsalelossdisallowed:'washSaleLossDisallowed', category:'form8949Box', form8949box:'form8949Box', term:'term', adjustmentcodes:'adjustmentCodes', adjustment:'adjustment', basisreported:'basisReported', summary:'summary'};
      const headings = cells[0].map((s) => aliases[s.trim().toLowerCase().replace(/[^a-z0-9]/g,'')]);
      if (!headings.includes('proceeds') || !headings.includes('costBasis')) throw new Error('Use headings including Description, Date acquired, Date sold, Proceeds, Cost basis and Category. Amounts are in dollars.');
      const rows = cells.slice(1).filter((r) => r.some((s) => s.trim())).map((row,index) => {
        const record = emptyRecord(fields);
        row.forEach((cell,i) => {
          const key = headings[i];
          if (!key) return;
          const field = fields.find((f) => f.key === key);
          if (!field) return;
          if (field.type === 'money') {
            const number = Number(cell.replace(/[$,]/g,'').replace(/^\((.*)\)$/, '-$1'));
            if (!Number.isFinite(number)) throw new Error(`Please check the amount on sale ${index+1}.`);
            record[key] = Math.round(number*100);
          } else if (field.type === 'check') record[key] = /^(true|yes|1)$/i.test(cell);
          else record[key] = key === 'form8949Box' ? cell.toUpperCase() : cell;
        });
        if (record.form8949Box) {
          const options = lists[fields.find((f) => f.key==='form8949Box')?.list ?? ''] ?? [];
          if (!options.some((c) => c.value===record.form8949Box)) throw new Error(`Please check the category on sale ${index+1}. Use the Form 8949 box letter from your statement.`);
        }
        return record;
      });
      if (rows.length > max) throw new Error(`There is room for ${max} more sales in this document.`);
      onImport(rows); setText(''); setError(''); setOpen(false);
    } catch(e) { setError((e as Error).message); }
  };
  return <div className="sxt-sales-import"><Button small label={open ? 'Close spreadsheet import' : 'Paste or import sales from a spreadsheet…'} onClick={() => setOpen(!open)} />
    {open && <div><p>Paste rows with headings, or choose a comma-separated values file. Use dollars for amounts. SerieX checks the sales against your statement totals after saving.</p>
      <input type="file" accept=".csv,.tsv,text/csv,text/tab-separated-values" aria-label="Import sales spreadsheet" onChange={async(e) => { const file=e.target.files?.[0]; if(file) { if(file.size>5_000_000) setError('Please use a file smaller than 5 MB.'); else setText(await file.text()); } }} />
      <TextArea aria-label="Sales rows from a spreadsheet" value={text} rows={5} placeholder={'Description\tDate acquired\tDate sold\tProceeds\tCost basis\tCategory\nFund\t2024-01-03\t2026-06-10\t1200\t1000\tD'} onChange={setText} />
      {error && <p className="sxt-error" role="alert">{error}</p>}<Button label="Add imported sales" onClick={parse} disabled={!text.trim()} /></div>}
  </div>;
}

export function parseDelimited(text: string): string[][] {
  const delimiter = text.split(/\r?\n/,1)[0]?.includes('\t') ? '\t' : ',';
  const rows: string[][]=[]; let row:string[]=[]; let cell=''; let quoted=false;
  text=text.replace(/^\uFEFF/,'');
  for(let i=0;i<text.length;i++) {
    const c=text[i];
    if(c==='"') { if(quoted && text[i+1]==='"') { cell+='"';i++; } else quoted=!quoted; }
    else if(c===delimiter && !quoted) { row.push(cell);cell=''; }
    else if((c==='\n' || c==='\r') && !quoted) { if(c==='\r' && text[i+1]==='\n')i++; row.push(cell);rows.push(row);row=[];cell=''; }
    else cell+=c;
  }
  if(quoted) throw new Error('A quoted cell is not closed. Please check the spreadsheet file.');
  if(cell || row.length) { row.push(cell);rows.push(row); }
  return rows;
}
