import { useState } from 'react';
import { BookOpen, ReceiptText } from 'lucide-react';
import { useView, type BooksWorkspace } from '@/state/view';

export function WorkspaceChoice() {
  const [selected, setSelected] = useState<BooksWorkspace>('bookkeeping');
  const choose = useView((s) => s.setWorkspace);
  return (
    <main className="sx-workspace-choice">
      <form
        onSubmit={(e) => {
          e.preventDefault();
          choose(selected);
        }}
      >
        <fieldset>
          <legend>How will you use SerieX Books?</legend>
          {(
            [
              {
                value: 'bookkeeping',
                title: 'Bookkeeping only',
                words:
                  'Import bank activity, categorize transactions, reconcile accounts and prepare financial reports.',
                Icon: BookOpen,
              },
              {
                value: 'full',
                title: 'Bookkeeping, invoicing and orders',
                words: 'Also manage customers, invoices, bills, purchasing and inventory.',
                Icon: ReceiptText,
              },
            ] as const
          ).map(({ value, title, words, Icon }) => (
            <label key={value}>
              <input type="radio" name="workspace" checked={selected === value} onChange={() => setSelected(value)} />
              <Icon size={22} aria-hidden="true" />
              <span>
                <strong>{title}</strong>
                <small>{words}</small>
              </span>
            </label>
          ))}
        </fieldset>
        <p>You can change this on Home or in the View menu.</p>
        <button type="submit" className="sx-shell-btn sx-primary">
          Continue
        </button>
      </form>
    </main>
  );
}
