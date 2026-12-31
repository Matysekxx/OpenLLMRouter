"""Optional dashboard E2E smoke: requires Playwright and a local Chromium.

Start fixture server first: go run ./internal/web/testdata/browser
Then run: python3 internal/web/testdata/browser/smoke.py /path/to/chromium
No real provider request is made. The fixture accepts only a disposable test token.
"""
import sys

from playwright.sync_api import sync_playwright, expect

with sync_playwright() as p:
    browser = p.chromium.launch(
        executable_path=sys.argv[1] if len(sys.argv) > 1 else None,
        args=["--no-sandbox", "--disable-gpu", "--disable-dev-shm-usage"],
        headless=True,
    )
    page = browser.new_page(viewport={"width": 1280, "height": 900})
    errors = []
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.on("console", lambda m: errors.append(m.text) if m.type == "error" and "401" not in m.text else None)
    page.goto("http://127.0.0.1:17809/dashboard/", wait_until="networkidle")
    assert page.get_by_role("heading", name="Connect to your router").is_visible()
    page.locator("#token").fill("bad-token")
    page.locator("#connect").click()
    expect(page.locator("#auth-error")).to_contain_text("Token rejected")
    page.locator("#token").fill("test-router-token")
    page.locator("#connect").click()
    expect(page.locator("#metric-models")).to_have_text("1")
    assert page.locator("#token").input_value() == ""
    assert page.locator("#connection").inner_text() == "Connected"
    assert "alpha" in page.locator("#providers-body").inner_text()
    assert "500 ms" in page.locator("#stats-body").inner_text()
    if len(sys.argv) > 2:
        page.screenshot(path=sys.argv[2], full_page=True)
    page.get_by_role("button", name="Model catalog").click()
    expect(page.locator('section[aria-label="Model catalog"]')).to_be_visible()
    assert "maker/model" in page.locator("#catalog-body").inner_text()
    preference = page.get_by_label("Preferred endpoint for maker/model")
    preference.select_option(label="beta / m2")
    expect(page.locator("#notice")).to_contain_text("Preference saved")
    assert preference.locator("option:checked").inner_text() == "beta / m2"
    preference.select_option(value="")
    expect(page.locator("#notice")).to_contain_text("Automatic routing restored")
    page.locator("#tier").select_option("verified_free")
    assert "beta/paid" not in page.locator("#catalog-body").inner_text()
    page.locator("#search").fill("nonsense")
    assert page.locator("#catalog-body").inner_text() == "No offers match the filters."
    page.get_by_role("button", name="API playground").click()
    page.locator("#play-prompt").fill("Hello")
    page.locator("#send").click()
    expect(page.locator("#play-output")).to_contain_text("Hello, user!")
    page.get_by_role("button", name="Configuration").click()
    page.locator("#load-config").click()
    expect(page.locator("#config-json")).to_contain_text("alpha")
    assert 'wire_api = "responses"' in page.locator("#codex-config").inner_text()
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0
    page.locator("#disconnect").click()
    assert page.get_by_role("heading", name="Connect to your router").is_visible()
    assert not page.locator("#catalog-body").inner_text()
    assert "Hello, user!" not in page.locator("#play-output").inner_text()
    assert not errors, errors
    page.set_viewport_size({"width": 390, "height": 844})
    page.locator("#token").fill("test-router-token")
    page.locator("#connect").click()
    expect(page.locator("#metric-models")).to_have_text("1")
    page.get_by_role("button", name="Overview").click()
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth+1")
    browser.close()
    print("Browser smoke passed: auth, Alpine navigation, filtering, preference and clear, playground, config, no browser storage, lock, CSP console, mobile width.")
