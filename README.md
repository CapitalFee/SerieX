# SerieX

Keep the books, run payroll, and plan and prepare a U.S. household federal tax return in one free desktop app. Company and household files live on your computer. Try the sample landscaping business or the Ferrante household to explore with realistic numbers.

[Install SerieX](#install) · [Books](#seriex-books) · [Payroll](#seriex-payroll) · [Tax planning and preparation](#seriex-tax) · [Screenshots](#screenshots)

## Why SerieX

Start with the work you have today. If all you need is a monthly close, choose *Bookkeeping only*, import a bank statement, categorize the transactions and open your profit and loss report. You can turn on invoicing and orders later. If you already keep books in QuickBooks® Desktop, preview an import and check the trial balance before moving over.

When payday comes, review take-home pay and employer taxes before recording the checks in Books. At tax time, open a separate household file and follow an amount from the federal return back to the entries behind it.

You can also explore a decision before acting. Compare a charitable gift across two tax years, build a component-by-component depreciation worksheet for a rental house, or generate an accountable reimbursement policy and an employee expense report. Tax also suggests strategies from the household’s own records. A business owner can compare hiring a relative or incorporating, while an investor can open the worksheet for a specific loss lot.

SerieX works offline, keeps automatic backups, and includes a closing date and audit trail. The source is public, and there’s no subscription.

## Install

SerieX runs on macOS 13 (Ventura) or later, Windows 10 or 11 (64-bit), and Ubuntu 22.04 or later (64-bit). On a Mac and on Windows you do not need an administrator password. On Ubuntu, the install asks for your password once.

### Mac

1. Open **Terminal**, the Mac app where you can type commands. It is in **Applications > Utilities**.
2. Paste this line and press **Return**:

```bash
curl -fsSL https://github.com/CapitalFee/SerieX/releases/latest/download/install.sh | bash
```

### Windows

1. Click **Start**, type `PowerShell` and press **Enter**. A window opens where you can type commands.
2. Paste this line and press **Enter**:

```powershell
irm https://github.com/CapitalFee/SerieX/releases/latest/download/install.ps1 | iex
```

### Ubuntu

1. Open **Terminal**: press **Ctrl+Alt+T**.
2. Paste this line with **Ctrl+Shift+V** and press **Enter**:

```bash
wget -qO- https://github.com/CapitalFee/SerieX/releases/latest/download/install.sh | bash
```

3. When it asks, type your password (the one you use to log in) and press **Enter**. You may not see anything while you type; that is normal. Ubuntu needs it to install apps.

SerieX opens when the install is done. The command downloads the latest release of SerieX, checks that the download is complete and undamaged, and installs it. On a Mac and on Windows, it also removes the mark your computer puts on files downloaded from the internet, so you do not see the usual warning. On Ubuntu, it installs SerieX with Ubuntu's own app installer, which also adds anything SerieX needs. Only run it if you trust this project. [What the install command does](docs/user-guide.md#what-the-install-command-does) has the details.

**To update,** run the same command again. It closes SerieX, so save your work first. Your company files are kept.

### Prefer a download?

The command above is the easiest way. If you would rather use an installer file, get the one for your computer from the [latest release](https://github.com/CapitalFee/SerieX/releases/latest):

| Your computer | File |
|---|---|
| Mac with Apple silicon (M1 or later) | [`SerieX-mac-arm64.dmg`](https://github.com/CapitalFee/SerieX/releases/latest/download/SerieX-mac-arm64.dmg) |
| Mac with an Intel processor | [`SerieX-mac-x64.dmg`](https://github.com/CapitalFee/SerieX/releases/latest/download/SerieX-mac-x64.dmg) |
| Windows, 64-bit | [`SerieX-Setup-x64.exe`](https://github.com/CapitalFee/SerieX/releases/latest/download/SerieX-Setup-x64.exe) |
| Ubuntu, 64-bit Intel or AMD (most PCs) | [`SerieX-linux-amd64.deb`](https://github.com/CapitalFee/SerieX/releases/latest/download/SerieX-linux-amd64.deb) |
| Ubuntu, 64-bit ARM | [`SerieX-linux-arm64.deb`](https://github.com/CapitalFee/SerieX/releases/latest/download/SerieX-linux-arm64.deb) |

**Not sure which Mac you have?** Open the Apple menu and choose **About This Mac**. "Chip: Apple M…" means Apple silicon. "Processor: … Intel …" means an Intel Mac.

These files are not signed with a developer certificate, which is how your computer learns who made an app. Because of that, your computer warns you the first time you open SerieX. You only need to get past it once:

- **Mac:** open the `.dmg` file and drag SerieX to **Applications**. In **Applications**, right-click (or Control-click) SerieX, choose **Open**, then click **Open** again. If your Mac only offers **Done** or **Move to Trash**, click **Done**, open **System Settings > Privacy & Security** and click **Open Anyway** next to SerieX.
- **Windows:** run the file. When the blue "Windows protected your PC" window appears, click **More info**, then **Run anyway**.

On Ubuntu there is no warning. Install the downloaded file in Terminal with `sudo apt install ~/Downloads/SerieX-linux-amd64.deb` (on an ARM computer, use the arm64 file). A note that the download is "performed unsandboxed" is normal.

To update, download the new file and install it the same way.

### First start

1. Open **SerieX**. The first time, SerieX Books (the bookkeeping app) opens. After that, SerieX opens the app you used last.
2. Choose your Books workspace, then choose **Create a new company** and answer a few questions, or choose **Explore the sample company** to try everything with made-up data first.
3. To switch between bookkeeping, payroll and household tax preparation, click the **apps** button (the square of nine dots at the top left). The same company stays open between Books and Payroll; Tax uses separate household files.

## What it does

### SerieX Books

- **Setup:** a short guided setup suggests a chart of accounts for your kind of business, such as retail, construction, consulting, restaurant, nonprofit, manufacturing or services. You can keep several company files, and a sample company with 18 months of activity lets you practice.
- **Customers and sales:** customers and jobs, estimates, invoices, sales receipts, statement charges and statements, payments with discounts and credits, credit memos and refunds, and billable costs added to invoices. You can print invoices, estimates, sales receipts, credit memos and statements.
- **Vendors and purchases:** purchase orders, receiving items, bills, bill payments with discounts and credits, vendor credits, and 1099 reports.
- **Banking:** checks you can print, deposits, transfers, credit card charges and credits, registers with running balances, and reconciliation. Import activity from files you download from your bank's website (`.ofx`, `.qfx`, `.qbo` or `.csv`), match it to what you already entered, and let bank rules sort repeating transactions. SerieX suggests rules from your history. It never connects to your bank itself.
- **Inventory:** items tracked at average cost, quantity and value adjustments, stock status, valuation and a physical count worksheet.
- **Sales tax:** tax items and combined rates (for example state plus county), liability reports and tax payments.
- **Organize and plan:** journal entries, classes for locations or departments, budgets with budget versus actual, memorized and scheduled transactions, reminders, a to-do list and a calendar.
- **Reports:** about 80 reports, including profit and loss, balance sheet, cash flows, trial balance, general ledger, customer and vendor aging, sales, purchases, inventory, sales tax and the audit trail. Click any amount to see the transactions behind it. Choose accrual or cash basis, compare periods, pick your own columns and filters, save report settings, print, and export to spreadsheets.
- **Control:** users with passwords, a closing date, an audit trail, a company file check and repair, and automatic and manual backups.
- **Moving data:** import and export lists as CSV files, which open in any spreadsheet program, and bring your books over from QuickBooks® Desktop. [How the import works](docs/user-guide.md#import-from-quickbooks-desktop)

Choose **Bookkeeping only** for bank imports, categorization, reconciliation and financial statements. Choose **Bookkeeping, invoicing and orders** for sales and purchasing. Switch views on Home at any time.

### SerieX Payroll

For employers in the United States.

- Pay schedules (for example weekly, every two weeks, twice a month or monthly), plus one-off and final paychecks.
- Hourly pay, salary, overtime, bonuses, commissions, tips and reimbursements.
- Deductions before and after tax, such as 401(k), Roth 401(k), health insurance and health savings accounts, plus company contributions and matching, with yearly limits.
- Tax tables for 2025 and 2026: federal income tax withholding for both the old and the new Form W-4, Social Security, Medicare and federal unemployment, plus state income tax, unemployment, and disability or paid-leave programs for all 50 states and Washington, DC. Local taxes can be added.
- Sick and vacation hours.
- Every paycheck, tax payment and adjustment is recorded in SerieX Books, with a check that payroll and the books agree.
- Tax due dates and payments, Forms 941, 940, W-2 and W-3, the electronic W-2 file for the Social Security Administration, and a quarterly state wage summary.
- Printed paychecks and pay stubs, payroll reports, and a mid-year start with year-to-date amounts.

SerieX Payroll does not move money. It records direct deposit details, but it does not send the deposits, and it does not file or pay taxes for you. Its tax tables cover 2025 and 2026 and need an update for each new year. They were compiled from official government publications and can contain mistakes, so check your state's rates in **Employees > Tax Tables** before your first payroll.

### SerieX Tax

Prepare a supported U.S. individual federal return or compare a proposal with your current figures. The technique guide covers investing, retirement, charitable giving, business expenses and property. Each topic explains the rule, describes how people use it and links to primary sources.

On household Home or in Plan, personalized recommendations explain which facts triggered each suggestion. Choose *Fine-tune recommendations* to answer a relevant follow-up, skip it, or add an activity missing from the return. For a rental, the service date changes the next step. For a business, plans for future profits help determine whether a corporation comparison is worth doing. These rules run on your computer.

Under *Plan → Strategy tools*, create and save worksheets for the household and year. Open a tool directly from a strategy to bring its context with you. Tools include a rental cost segregation comparison, an accountable-plan policy and expense report, a wash-sale worksheet, a charitable gift register and an IRA giving letter. Print a document, save a PDF or download a copy for your records. A family payroll worksheet documents work by a child, parent, grandparent or spouse. A C corporation comparison shows owner pay, company cash, and tax on eventual dividends. A separate checklist covers moving the business. Eligible family wages, software and drilling costs can be carried into a Schedule C planning scenario.

From household Home, you can connect Claude Desktop or OpenAI Codex to review personalized recommendations, explore techniques, compare plans and generate worksheets. Each household controls whether its assistant can preview results, save a new plan, or also save a new worksheet.

- Enter tax documents and household details, see Form 1040 and its schedules, and follow each amount back to its source.
- Try retirement contributions, health savings, charitable gifts, investment losses and other strategies in separate plans without changing the return.
- Compare plans and two years, find plans within your cash and paycheck limits, and save a dated planning report.
- Save official federal return PDFs to print, sign and mail. There is no electronic filing and no state return.
- Keep household files and backups on your computer. Identity and bank numbers are entered only at print time, with optional encrypted storage outside household files.
- 2025 returns, 2026 returns using the embedded draft forms until updated, and 2027 planning. Final printing requires final IRS forms and completed checks; estimated amounts are labeled.

### Also included

- **One desktop app** for all three, which works without an internet connection.
- **AI assistants (optional):** let an AI assistant app on your computer, such as the Claude or ChatGPT desktop app, Claude Code or Codex, read your books and answer questions like "Which customers are overdue?". It stays off until a SerieX administrator turns it on under **AI Assistants** in the left sidebar, and it can only look unless that administrator also allows changes. [More about AI assistants](docs/user-guide.md#ai-assistants). A free skill also teaches assistants how to work in SerieX: [install the SerieX skill](docs/user-guide.md#use-the-seriex-skill).

> SerieX provides bookkeeping, payroll and tax preparation software, not tax, legal or accounting advice. Check your numbers and forms, and ask an accountant or tax professional when in doubt.

## Screenshots

A rental property worksheet in SerieX Tax compares first-year depreciation and shows the assumptions behind the estimate.

![Residential rental worksheet showing additional depreciation and an illustrative tax reduction for the sample household](docs/images/tax-planning.png)

SerieX Books with the sample company.

**The home screen**, with income and expenses at a glance:

![SerieX Books home screen for the sample company: money in, money out, bank balances, tasks and the everyday tasks list](docs/images/books-home.png)

**An invoice**, with the customer's balance and recent transactions on the side:

![An invoice in SerieX Books with the customer's balance and recent transactions on the side](docs/images/books-invoice.png)

**A profit and loss report**, on accrual or cash basis:

![A profit and loss report in SerieX Books with accrual and cash basis options](docs/images/books-report.png)

## Help

- **[User guide](docs/user-guide.md):** where your company files are, backups, updating and removing SerieX, the QuickBooks® Desktop import, AI assistants, and what to do if something goes wrong.
- **[Privacy and legal](docs/privacy-and-legal.md):** what SerieX keeps on your computer, what it never sends, the license in plain words, and trademarks.
- **Something not working?** [Open an issue](https://github.com/CapitalFee/SerieX/issues) and say what you did and what you saw.
- **Found a security problem?** Please report it privately, as described in [SECURITY.md](SECURITY.md).
- **Developers:** [run SerieX from source, build the installers and find your way around the code](docs/development.md).

## License

SerieX is free software under the GNU Affero General Public License, version 3 or later. The full text is in [LICENSE](LICENSE), and [Privacy and legal](docs/privacy-and-legal.md#the-license-in-plain-words) explains it in plain words.

QuickBooks is a registered trademark of Intuit Inc. SerieX is an independent project and is not affiliated with, endorsed by or sponsored by Intuit Inc. Other trademarks are listed in [Privacy and legal](docs/privacy-and-legal.md#trademarks).
