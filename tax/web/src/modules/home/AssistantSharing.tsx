import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/api/client';
import { Button } from '@/components';

type Mode = 'off' | 'read' | 'plans' | 'worksheets';
interface Sharing {
  mode: Mode;
  available: boolean;
  command: string;
  args: string[];
}

export function AssistantSharing({ household }: { household: string }) {
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState('');
  const client = api.for(household);
  const access = useQuery({
    queryKey: ['tax-assistant-access', household],
    enabled: open,
    staleTime: 0,
    queryFn: () => client.get<Sharing>('/assistant-access'),
  });
  async function change(mode: Mode) {
    setBusy(true);
    setMessage('');
    try {
      await client.put('/assistant-access', { mode });
      await access.refetch();
    } catch (err) {
      setMessage((err as Error).message);
    } finally {
      setBusy(false);
    }
  }
  const config = access.data;
  const claude = config
    ? JSON.stringify({ mcpServers: { 'seriex-tax': { command: config.command, args: config.args } } }, null, 2)
    : '';
  const codex = config
    ? '[mcp_servers.seriex-tax]\ncommand = ' +
      JSON.stringify(config.command) +
      '\nargs = ' +
      JSON.stringify(config.args)
    : '';
  return (
    <details className="sxt-panel" onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary>AI assistants · connect Claude or Codex</summary>
      {open && (
        <div>
          <p>
            Choose what an assistant can do with this household until you quit Tax. An assistant you use may send the
            information it reads to its provider.
          </p>
          {access.isLoading && <p role="status">Checking sharing…</p>}
          {access.error && <p role="alert">{(access.error as Error).message}</p>}
          {config &&
            (config.available ? (
              <>
                <label>
                  Household access{' '}
                  <select value={config.mode} disabled={busy} onChange={(e) => void change(e.target.value as Mode)}>
                    <option value="off">Off</option>
                    <option value="read">Read recommendations, totals and comparisons</option>
                    <option value="plans">Read, compare and save new plans</option>
                    <option value="worksheets">Read, compare and save new plans and worksheets</option>
                  </select>
                </label>
                <p>Read access includes the facts and optional answers behind recommendations. Saved plans appear in Plan. Saved documents appear under Strategy tools. Filing, print-time identity numbers and bank details stay in Tax.</p>
                <details>
                  <summary>Connection settings</summary>
                  <p>
                    Keep the desktop app open. Add the entry to the matching configuration on this computer, keep any
                    existing servers, then restart the assistant.
                  </p>
                  {[
                    ['Claude Desktop', 'claude_desktop_config.json', claude],
                    ['OpenAI Codex', '~/.codex/config.toml', codex],
                  ].map(([name, file, value]) => (
                    <section key={name}>
                      <h4>{name}</h4>
                      <label>
                        {file}
                        <textarea
                          aria-label={name + ' configuration'}
                          readOnly
                          value={value}
                          rows={name === 'OpenAI Codex' ? 3 : 8}
                          style={{ width: '100%' }}
                        />
                      </label>
                      <Button
                        small
                        label={'Copy ' + name + ' settings'}
                        onClick={() =>
                          void navigator.clipboard
                            .writeText(value)
                            .then(() => setMessage('Settings copied.'))
                            .catch(() => setMessage('Select and copy the settings above.'))
                        }
                      />
                    </section>
                  ))}
                  <p>Try “Compare my available tax strategies and show the change in my projected refund.”</p>
                </details>
              </>
            ) : (
              <p>Open the local desktop version of Tax to connect an assistant.</p>
            ))}
          {message && <p role="status">{message}</p>}
        </div>
      )}
    </details>
  );
}
