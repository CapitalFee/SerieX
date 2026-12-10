"""Start an installed SerieX desktop in a new profile and exercise its bundled servers."""

import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time
from urllib.error import HTTPError, URLError
from urllib.request import Request, urlopen


PRODUCTS = ("books", "payroll", "tax")


def require(value, message):
    if not value:
        raise AssertionError(message)


def request(base, path, body=None):
    data = None if body is None else json.dumps(body).encode()
    req = Request(base + "/api" + path, data=data, headers={"Content-Type": "application/json"})
    try:
        with urlopen(req, timeout=30) as response:
            return json.load(response)
    except HTTPError as exc:
        raise RuntimeError(f"{req.get_method()} {path}: {exc.code} {exc.read(500).decode()}") from exc


def wait_for_products(profile, desktop):
    deadline = time.monotonic() + 75
    while time.monotonic() < deadline:
        if desktop.poll() is not None:
            raise RuntimeError(f"Desktop exited during startup with code {desktop.returncode}")
        try:
            servers = json.loads((profile / "servers.json").read_text())
            bases = {k: f"http://127.0.0.1:{servers[k]['port']}" for k in PRODUCTS}
            for name, base in bases.items():
                info = request(base, "/info")
                require(info["app"] == "SerieX " + name.title(), f"Wrong app at {base}")
                if not all(info[other + "Reachable"] for other in PRODUCTS if other != name):
                    break
            else:
                return bases
        except (FileNotFoundError, KeyError, json.JSONDecodeError, URLError, ConnectionError):
            pass
        time.sleep(0.25)
    raise TimeoutError("The desktop did not start three mutually reachable services")


def exercise(bases, profile):
    for base in bases.values():
        with urlopen(base + "/", timeout=10) as page:
            require(b'id="root"' in page.read(), f"Missing web app at {base}")

    company = request(bases["books"], "/companies/sample", {})
    require(Path(company["path"]).resolve().is_relative_to(profile.resolve()), "Unexpected company location")
    company_path = "/c/" + company["id"]

    def scoped(product, path, body=None):
        return request(bases[product], company_path + path, body)

    accounts = scoped("books", "/accounts")
    bank = next(a["id"] for a in accounts if a["type"] == "Bank")
    customer = scoped("books", "/names?kind=customer")[0]["id"]
    item = scoped("books", "/items")[0]["id"]
    reports = scoped("books", "/reports")
    for report in reports:
        params = {"account_quickreport": f"accountId={bank}", "name_quickreport": f"nameId={customer}",
                  "item_quickreport": f"itemId={item}"}.get(report["key"], "")
        result = scoped("books", "/reports/" + report["key"] + "?dates=all&" + params)
        require(result["key"] == report["key"] and isinstance(result["rows"], list), report["key"])
        if report["key"] == "trial_balance":
            total = result["rows"][-1]["cells"]
            require(total["debit"] == total["credit"] and total["debit"] > 0, "Trial balance does not balance")
    print(f"Passed {len(reports)} Books reports on the sample ledger", flush=True)

    request(bases["payroll"], "/companies/" + company["id"] + "/setup", {
        "primaryState": "CA", "ein": "12-3456789", "firstPayrollYear": 2026, "payFrequency": "biweekly",
        "createAccounts": True, "createAgencies": True, "defaultBankAccountId": bank,
    })
    hourly = next(i["id"] for i in scoped("payroll", "/items") if i["name"] == "Hourly Wage")
    employee = scoped("payroll", "/employees", {
        "firstName": "Sample", "lastName": "Employee", "workState": "CA", "payFrequency": "biweekly",
        "earnings": [{"itemId": hourly, "rate": 25, "qty": 80}],
    })
    pay = {"employeeId": employee["id"], "periodStart": "2026-10-04", "periodEnd": "2026-10-17",
           "checkDate": "2026-10-23", "bankAccountId": bank, "lines": [{"itemId": hourly, "rate": 25, "qty": 80}]}
    preview = scoped("payroll", "/paychecks/calculate", pay)
    saved = scoped("payroll", "/paychecks", pay)
    check = scoped("payroll", "/paychecks/" + str(saved["id"]))
    require(check["gross"] == 2000 and 0 < check["net"] == preview["net"] < 2000, "Paycheck differs from preview")
    posting = scoped("books", "/txns/" + str(check["booksTxnId"]))
    require(posting["type"] == "CHK" and abs(posting["amount"]) == check["net"], "Wrong Books posting")
    totals = scoped("payroll", "/forms/w2?year=2026")["w3"]
    require(totals["box1"] == check["gross"] and totals["count"] == 1, "W-3 does not reconcile")
    print("Passed Payroll setup, preview, posted paycheck, Books integration and W-3", flush=True)

    hh = request(bases["tax"], "/households/sample", {})
    year = "/h/" + hh["id"] + "/y/2026"
    advice = request(bases["tax"], year + "/recommendations")
    require(advice["matches"] and advice["questions"], "Missing automatic advice or targeted questions")
    sources = request(bases["tax"], year + "/bring-in")
    require(any(s["company"] == company["id"] for s in sources["books"]["choices"]), "Books income unavailable")
    choice = next(s for s in sources["payroll"]["choices"] if s["company"] == company["id"])
    require(choice["amount"] == 200000, "Imported W-2 wages must be expressed in cents")
    imported = request(bases["tax"], year + "/bring-in", {"ref": choice["ref"], "person": "taxpayer"})
    require(imported["document"] > 0, "Missing imported W-2 document")
    print("Passed Tax recommendations, planning questions and import of posted wages", flush=True)


def main():
    binary = Path(sys.argv[1]).resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="seriex-release-") as temp:
        profile = Path(temp)
        with (profile / "desktop.log").open("w") as log:
            desktop = subprocess.Popen([str(binary)], env={**os.environ, "SERIEX_DATA_DIR": temp},
                                       stdout=log, stderr=subprocess.STDOUT)
            try:
                exercise(wait_for_products(profile, desktop), profile)
            except Exception:
                print((profile / "desktop.log").read_text(errors="replace")[-2000:], file=sys.stderr)
                raise
            finally:
                if desktop.poll() is None:
                    if os.name == "nt":
                        subprocess.run(["taskkill", "/PID", str(desktop.pid), "/T", "/F"], check=False)
                    else:
                        desktop.terminate()
                    desktop.wait(timeout=30)


if __name__ == "__main__":
    main()
