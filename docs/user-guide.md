# SerieX user guide

How to install SerieX is in the [README](../README.md#install). This guide covers the rest.

- [What the install command does](#what-the-install-command-does)
- [Updating](#updating)
- [Your company files](#your-company-files)
- [Backups](#backups)
- [Import from QuickBooks® Desktop](#import-from-quickbooks-desktop)
- [AI assistants](#ai-assistants)
- [Remove SerieX](#remove-seriex)
- [If something goes wrong](#if-something-goes-wrong)

## What the install command does

**Mac:** the command downloads SerieX from the latest release, checks it against the `SHA256SUMS` file published with that release (this proves the download is complete and undamaged, not who made it), installs SerieX in **Applications** and opens it. It removes the mark macOS puts on files downloaded from the internet, so macOS does not show its usual warning. If your user account cannot write to **Applications**, SerieX goes into the **Applications** folder inside your home folder instead. You do not need an administrator password.

**Windows:** the command downloads SerieX from the latest release, checks it against the `SHA256SUMS` file, installs it for your user account only in `%LOCALAPPDATA%\Programs\SerieX`, adds it to the Start menu and opens it. It unblocks the downloaded files, so Windows does not show its usual warning for apps from the internet. You do not need administrator rights.

**Ubuntu:** the command downloads the SerieX package for your computer from the latest release, checks it against the `SHA256SUMS` file, and installs it with apt, Ubuntu's own app installer. apt needs your password, so the command asks for it once; only that step runs as administrator. SerieX goes into `/opt/SerieX` and appears in your apps, and apt adds any parts of Ubuntu that SerieX needs and that are missing. Then SerieX opens. To open it later, press the **Super** key (the one with the Windows logo) and type `SerieX`.

Only run the command if you trust this project.

## Updating

Run the same install command again. It closes SerieX, replaces it with the newest version and keeps your company files. Save your work first. On a Mac and on Ubuntu, the update stops if a window still has unsaved changes, so you can save them.

If you installed from a downloaded file, download the new file and install it the same way.

## Your company files

SerieX keeps your books in this folder:

- **Mac:** `~/Library/Application Support/SerieX` (in Finder, choose **Go > Go to Folder** and paste this path)
- **Windows:** `%APPDATA%\SerieX` (paste this into the address bar of File Explorer)
- **Ubuntu:** `~/.config/SerieX`, a hidden folder (in **Files**, press **Ctrl+L**, paste this path and press **Enter**)

You can also right-click an empty spot of the SerieX window and choose **Open Data Folder**.

The `books`, `payroll` and `tax` subfolders hold the separate app files. Tax households use `.sxt` files; never rename one to a Books or Payroll extension.

Updating or removing SerieX never deletes this folder.

## Backups

SerieX backs up each company by itself, whenever the company changed since its last backup:

- once a day,
- and when you close the company with **File > Close Company** or quit SerieX.

On Windows, quit SerieX before you sign out, restart or shut down the computer. Windows closes programs that are still open without giving SerieX time to make that backup.

It keeps the latest 14 backups of each company, in the `books/backups/<company>` folder inside the folder above.

- To back up right away, choose **File > Back Up Company > Back Up Now**.
- To change how many backups are kept, pick another folder, or turn automatic backups off, choose **File > Back Up Company > Automatic Backup Settings**.
- To bring a backup back, choose **File > Open or Restore Company**.

These backups stay on the same computer. Now and then, also save a backup to an external drive or to cloud storage with **File > Back Up Company > Create Local Backup**.

Automatic backups cover SerieX Books only. SerieX Payroll data (employees, paychecks and tax forms) is in the `payroll` folder inside the folder above and is not backed up automatically. Copy that folder to an external drive or cloud storage after each payroll. If you restore a SerieX Books backup, payroll records made after that backup stay in SerieX Payroll, so check that payroll and the books still agree.

## Import from QuickBooks® Desktop

SerieX can bring your books over from files exported by QuickBooks® Desktop, into a new company file or into an open company that has no transactions yet. Choose **File > Utilities > Import > QuickBooks® Desktop (IIF files)**, or click **Import your books** on the welcome screen.

There are two ways:

- **Every transaction:** your lists (accounts, customers and jobs, vendors, other names, employees (as other names), items, classes, terms, payment and shipping methods, customer, vendor and job types, customer messages and sales reps) and your transactions (invoices, payments, deposits, checks, bills, bill payments, vendor credits, credit card charges and credits, journal entries, transfers, credit memos, sales receipts, statement charges and item receipts) from `.iif` files. QuickBooks® Desktop exports the lists itself, with **File > Utilities > Export > Lists to IIF Files**. The transactions need an IIF file made with an export tool or by your accountant.
- **Opening balances on a conversion date:** the lists, plus the Trial Balance, Open Invoices and Unpaid Bills Detail reports saved as CSV files. Transactions dated after the conversion date can be imported too.

A step-by-step guide shows what the files contain and lets you review how each entry is matched. A test run lists any problem, with its line in the file, before anything is saved. Afterwards, a printable report compares your new trial balance with the files and checks aging and the company file.

Bank rules and memorized transactions are not imported, because these export files do not include them. Instead of bank rules, the import suggests rules from how your transactions were classified. Group items, including sales tax groups, are not imported either, because the files do not list the items inside them. Estimates, sales orders and purchase orders are skipped, because they do not change your balances. Paychecks, and any other kind of transaction that SerieX Books has no form for, come in as journal entries with the same accounts and amounts. Payroll settings are not imported.

## AI assistants

You can let an AI assistant on the same computer read your books and answer questions about them, for example "Which customers are overdue?" or "How did this month compare with last month?".

- Click **AI Assistants** in the left sidebar to turn it on. It is set per company file, is off until an administrator turns it on, and can only look unless an administrator also allows changes.
- It works with assistant apps that run on your computer: the Claude desktop app and Claude Code, the ChatGPT desktop app (Work and Codex modes) and Codex, Grok Build, and other desktop apps that support the Model Context Protocol, such as Cursor, VS Code and LM Studio. The **AI Assistants** window shows the steps for each one. For the Claude desktop app, the **Set up Claude for me** button does it for you. Each release also includes the SerieX extension for Claude (a `.mcpb` file you can double-click to install).
- On Ubuntu, SerieX works with Claude Code, Codex, Grok Build, Cursor, VS Code and LM Studio. The `.mcpb` extension is for the Claude desktop app on Mac and Windows.
- The web and phone versions of these assistants cannot reach SerieX, because SerieX only runs on your own computer.
- What the assistant reads is sent to the company that runs it, unless the assistant app runs the AI model on your own computer, as LM Studio can. Transactions an assistant saves are recorded in the audit trail under the SerieX user it works as, marked "(AI assistant)".

### Use the SerieX skill

The SerieX skill is a set of instructions that teaches an AI assistant how SerieX works, how to keep your books correct and how to reach SerieX on your computer. It works with Claude and with Codex. Once it is installed, you can ask things like "Which customers owe us money?" or "Help me record this bill".

#### Claude app or claude.ai

1. Download [`seriex.skill`](https://github.com/CapitalFee/SerieX/releases/latest/download/seriex.skill) from the latest release.
2. In Claude, open **Customize > Skills**, click **+**, then **Create skill > Upload a skill**, and choose `seriex.skill`. Skills need **Code execution and file creation**, which you turn on in **Settings > Capabilities**.

Claude's chats run on Claude's computers, not on yours, so the skill alone cannot reach SerieX. In the Claude desktop app, also connect SerieX: click **AI Assistants** in SerieX's left sidebar, turn on sharing for the company file and click **Set up Claude for me**. In a chat in a web browser or on a phone, the assistant cannot reach SerieX at all. There it guides you click by click, reads reports you export from SerieX, and prepares files for SerieX to import.

#### Claude Code or Codex

These run on your computer, so the assistant can work in SerieX directly. Unzip `seriex.skill` into the assistant's skills folder, so that you get a folder named `seriex` there:

- Claude Code: `~/.claude/skills/seriex`
- Codex: `~/.agents/skills/seriex`

On a Mac, this Terminal command does it for Claude Code. For Codex, change `.claude` to `.agents`.

```bash
mkdir -p ~/.claude/skills && curl -fsSL -o /tmp/seriex.skill https://github.com/CapitalFee/SerieX/releases/latest/download/seriex.skill && unzip -oq /tmp/seriex.skill -d ~/.claude/skills
```

On Ubuntu, use this command instead. For Codex, again change `.claude` to `.agents`.

```bash
mkdir -p ~/.claude/skills && wget -qO /tmp/seriex.skill https://github.com/CapitalFee/SerieX/releases/latest/download/seriex.skill && python3 -m zipfile -e /tmp/seriex.skill ~/.claude/skills
```

If you have the SerieX source code, you can copy its `skills/seriex` folder there instead. On Windows, the folders are in your user folder (`%USERPROFILE%\.claude\skills` and `%USERPROFILE%\.agents\skills`), and `seriex.skill` is a ZIP file, so rename it to `seriex.zip` to unzip it. Start a new session afterwards.

#### Good to know

- SerieX must be open while the assistant works with it.
- In Claude Code and Codex, the skill talks to SerieX through a small helper script that needs [Python 3](https://www.python.org/downloads/).
- If your company file has passwords, log in once in your own Terminal, so that your password never goes through the chat. Do it again after SerieX restarts. For Codex, the path starts with `~/.agents`, and on Windows use `py` instead of `python3`.

  ```bash
  python3 ~/.claude/skills/seriex/scripts/seriex.py login
  ```

- **What the assistant may see and change.** When the assistant is connected through **AI Assistants** in SerieX, the settings there decide which company files it may see and whether it may change anything, and the skill follows them. The helper script is different: it works like any other program on your computer and can do what the SerieX user it logs in as can do, which is the administrator in a company file without passwords. Either way, the skill tells the assistant to show you each change and wait for your yes before saving it.

## Remove SerieX

Your company files are kept in all cases.

- **Mac:** drag SerieX from **Applications** to the Trash, or run this in Terminal:

  ```bash
  curl -fsSL https://github.com/CapitalFee/SerieX/releases/latest/download/install.sh | bash -s -- --uninstall
  ```

- **Windows:** open **Settings > Apps > Installed apps** (on Windows 10: **Settings > Apps > Apps & features**), find **SerieX** and choose **Uninstall**.
- **Ubuntu:** run this in Terminal:

  ```bash
  wget -qO- https://github.com/CapitalFee/SerieX/releases/latest/download/install.sh | bash -s -- --uninstall
  ```

  Or quit SerieX and run `sudo apt remove seriex`.

If you no longer need your company files either, delete the folder listed in [Your company files](#your-company-files).

## If something goes wrong

- **The Mac says SerieX "cannot be opened".** This happens when SerieX was installed from a downloaded file. Follow the Mac steps in [Prefer a download?](../README.md#prefer-a-download), or install with the Terminal command, which avoids the warning.
- **The Mac command says it could not replace the SerieX in Applications.** Another user on this Mac probably installed that copy. Drag it to the Trash and run the command again, or install a copy just for you in the Applications folder inside your home folder:

  ```bash
  curl -fsSL https://github.com/CapitalFee/SerieX/releases/latest/download/install.sh | SERIEX_INSTALL_DIR="$HOME/Applications" bash
  ```

- **Do not run the Mac or Ubuntu command with `sudo`.** On a Mac it does not need administrator rights. On Ubuntu it asks for your password itself when it needs it. It stops if you run it with sudo.
- **The Mac or Ubuntu command says SerieX is still open.** A window probably has unsaved changes. Save your work, quit SerieX, and run the command again.
- **Ubuntu says `curl: command not found`.** Use the `wget` command from the [README](../README.md#ubuntu) instead.
- **The Ubuntu command says "Ubuntu did not allow it".** Check the password first: it is the one you use to log in. If it is right, your account is not an administrator of the computer, and only an administrator can install apps. Ask the person who manages the computer to install SerieX, or to make your account an administrator in **Settings > Users** (on Ubuntu 24.04: **Settings > System > Users**).
- **The Ubuntu command waits, or stops, while Ubuntu installs updates.** Wait until **Software Updater** is done, then run the command again.
- **The Ubuntu command says SerieX is open for another user.** Ask them to save their work and quit SerieX, then run the command again.
- **The Ubuntu command says to run it in the Terminal app.** It needs a Terminal window to ask for your password. Press **Ctrl+Alt+T** to open Terminal and paste the command there.
- **SerieX starts but stays on a loading screen.** Quit SerieX completely and open it again. SerieX runs local helper programs for Books, Payroll and Tax. They only accept connections from your own computer, and if their usual ports are busy, SerieX picks free ones by itself.
- **Still stuck?** [Open an issue](https://github.com/CapitalFee/SerieX/issues) and say what you did and what you saw. The log can help: right-click an empty spot of the SerieX window and choose **Show Logs**. Check that it holds nothing private before you share it.

## Books and Payroll workspaces

In Books, choose **Bookkeeping only** on first open to import and categorize bank activity, reconcile, and open Profit and Loss or Balance Sheet from Home. Choose **Bookkeeping, invoicing and orders** for sales and purchasing workflows. Switch on Home or in **View** at any time. This is a display preference on this computer. Both views use the same company records.

Payroll Home takes you through employees, paychecks, tax payments and forms. Expand **All payroll tools and reports** for the full menu. Use the question marks beside pay dates and paycheck amounts for definitions.

## Household tax files

Choose SerieX Tax in the apps button or press Cmd+3 on Mac, Ctrl+3 on Windows and Ubuntu. Tax uses a household file with several years; it does not share a Books company file. Enter Documents, answer Details, review Return, try strategies in Plan, then use Print and file. A plan is a what-if and never changes your return.

Tax makes daily backups after the first change and on close, keeps the latest 14 automatic backups, and offers manual backups and restore from its Backups window. Identity and bank numbers never go in household files or backups. If you choose to remember them, they stay encrypted separately on this computer. Final return PDFs can contain these numbers: store them safely. SerieX does not file electronically or prepare state returns.

### Personalized tax recommendations

Open household Home or **Plan** for a year to see suggestions based on that household’s documents, income, dependents and activities. Each suggestion explains the facts behind it and opens its worksheet. A past or filed year shows checks on recorded transactions. A current or planning year can also show proposed actions.

Choose **Fine-tune recommendations** to answer one relevant question at a time. You can skip, revisit or change an answer. If a business or rental has no records yet, expand **Activities missing from this year’s records**. For a residential rental, the date it became available to rent determines whether the next step is a first-year comparison or a review of past depreciation. A property used only as a home gets neither suggestion. Answers belong to this household and year.

### Compare tax techniques or connect an assistant

In Tax, choose the year, open **Plan** and select **Technique guide**. Search by asset or transaction. A linked strategy opens the calculator for that household. Reference-only topics explain documents and elections that need separate review.

On household Home, expand **AI assistants**. Choose read access to share the household’s recommendations and planning answers, totals, available strategies and hypothetical comparisons. Choose **Read, compare and save new plans** to allow creation of named plans. To let the assistant save a generated document under **Plan > Strategy tools**, select **Read, compare and save new plans and worksheets**. Use **Connection settings** to add the local Tax helper to Claude Desktop or OpenAI Codex on the same computer. Keep existing servers in the configuration file. Restart the client after editing it. The setting applies to this household until you turn it off or quit Tax.

### Tax strategy worksheets

Open a household and tax year, then choose **Plan > Strategy tools**. A guide topic or strategy card also opens its related tools. Enter the facts, add supporting entries, and choose **Save draft** or **Generate and save document**. Saved worksheets appear in the tools list for that year and travel with household backups. Reopen a generated document to print, save PDF or download HTML.

For a rental house, use the residential rental cost segregation worksheet. Identify the rental use and service date, exclude land, document each component’s basis and classification, and select the applicable depreciation convention. A personally occupied home produces no rental depreciation. Existing rentals generate an inventory for review of prior depreciation. The first-year comparison applies to qualifying residential rentals under GDS. A marginal-rate illustration requires confirmation that the incremental deduction can be used.

For employee expenses, first generate an accountable reimbursement policy for adoption. Use the expense report to substantiate individual claims and reconcile advances. Keep the signed policy, receipts and payment confirmations together. An approved software or oil and gas workpaper can supply amounts to the current plan, where you choose the business and verify eligibility.


For family employment, record the actual employer, relationship, work dates, market pay and hours. Check the worker’s age on each date and review applicable payroll rules. For eligible Schedule C wages, open the tool from Plan, bring the amounts into a scenario and confirm the additional deductible costs. Review the employee’s own tax separately.

For incorporation, compare the existing business with a corporation earning future contracts. Enter owner pay, employer taxes, expected dividend rates and the share of profit to retain. The comparison shows current cash to the owner and the result after a later full payout. Use the transition worksheet to prepare the asset and debt inventory, elections and contract handoff for the chosen route.
