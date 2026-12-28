// Plays a game in real browsers: BASE=http://127.0.0.1:8080 node game.js  (SHOTS=<dir> keeps screenshots)
const { chromium, devices } = require(process.env.PLAYWRIGHT || 'playwright');
const assert = require('node:assert/strict');
const BASE = process.env.BASE || 'http://127.0.0.1:8080';
const shot = async (p, name) => { if (process.env.SHOTS) await p.screenshot({ path: `${process.env.SHOTS}/${name}.png`, fullPage: true }); };

(async () => {
  const browser = await chromium.launch({ executablePath: process.env.CHROME || undefined, args: ['--no-sandbox'] });
  const problems = [];
  const open = async (name, lang, options) => {
    const context = await browser.newContext({ viewport: { width: 1280, height: 800 }, locale: lang, ...options });
    await context.addInitScript((n) => { if (!localStorage.getItem('cn-name') && n) localStorage.setItem('cn-name', n); }, name);
    await context.addInitScript(() => { // remember the connections, to break them
      window.sockets = [];
      window.WebSocket = class extends WebSocket { constructor(...a) { super(...a); window.sockets.push(this); } };
    });
    await context.addInitScript(() => { // remember each note that sounds
      window.notes = [];
      const start = OscillatorNode.prototype.start;
      OscillatorNode.prototype.start = function (...a) { window.notes.push(`${this.type} ${this.frequency.value}`); return start.apply(this, a); };
    });
    const p = await context.newPage();
    p.setDefaultTimeout(6000);
    p.on('pageerror', (e) => problems.push(`${name}: ${e.message}`));
    p.on('console', (m) => { if (m.type() === 'error' && !m.text().includes('ERR_INTERNET_DISCONNECTED')) problems.push(`${name}: ${m.text()}`); });
    p.on('dialog', (d) => d.accept());
    return p;
  };
  const phone = { ...devices['iPhone 13'] };
  delete phone.defaultBrowserType;

  // key by key, as a person: fill() would not see a handler that stops the keys
  const type = async (p, field, text) => {
    await p.locator(field).pressSequentially(text);
    const v = await p.inputValue(field);
    if (v !== text) throw new Error(`typed "${text}" in ${field}, but it contains "${v}"`);
  };

  // the host makes a room
  const host = await open('', 'uk-UA');
  await host.goto(BASE);
  await shot(host, '01-start');
  await type(host, '#name', 'Оля');
  await type(host, '#code', 'abc234');
  await host.click('text=Створити гру');
  await host.waitForURL(/\/r\/[a-z0-9]{6}$/);
  const link = host.url();

  // the rules open in a new tab, in the language of the player; the room stays open
  const [rules] = await Promise.all([host.context().waitForEvent('page'), host.click('header a[href^="/rules"]')]);
  await rules.waitForSelector('h1:has-text("Правила гри")');
  assert.equal(await rules.locator('.rules section').count(), 8);
  await shot(rules, '14-rules');
  await rules.click('header button:text-is("RU")');
  await rules.waitForSelector('h1:has-text("Правила игры")');
  assert.equal(await rules.evaluate(() => document.documentElement.lang), 'ru');
  await rules.setViewportSize({ width: 360, height: 740 });
  assert.equal(await rules.evaluate(() => document.documentElement.scrollWidth - innerWidth), 0, 'the rules are wider than a phone');
  await shot(rules, '15-rules-phone');
  await rules.click('header button:text-is("UK")');
  // back: the tab with the room is open, so the rules only close; without it the room opens in place of the rules
  await Promise.all([rules.waitForEvent('close'), rules.click('text=До гри')]);
  assert.match(host.url(), /\/r\/[a-z0-9]+$/);
  const alone = await host.context().newPage();
  await alone.goto(host.url().replace('/r/', '/rules?room='));
  await alone.click('text=До гри');
  await alone.waitForURL(host.url());
  await alone.waitForSelector('.player.self');
  await alone.close();
  // the language of an older version is taken over one time
  const before = await open('Х', 'uk-UA');
  await before.addInitScript(() => { if (!sessionStorage.old) { sessionStorage.old = 1; localStorage.setItem('cn-lang', 'ru'); } });
  await before.goto(BASE);
  await before.waitForSelector('text=Создать игру');
  assert.deepEqual(await before.evaluate(() => [localStorage.getItem('cn-lang'), document.cookie]), [null, 'games-lang=ru']);
  await before.close();

  // the others come with the link
  const [red1, red2, blueCap, blue1] = await Promise.all([open('Ігор', 'uk-UA'), open('', 'ru-RU', phone), open('Алесь', 'be-BY'), open('Марк', 'ru-RU')]);
  await Promise.all([red1, red2, blueCap, blue1].map((p) => p.goto(link)));
  await type(red2, '#name', 'Света');
  await red2.click('text=Войти');
  await host.click('#red >> text=Стати капітаном');
  await blueCap.click('#blue >> text=Стать капитаном');
  await red1.click('#red >> text=Стати гравцем');
  await red2.click('#red >> text=Стать игроком');
  assert.equal(await host.locator('.start .go').isDisabled(), true, 'blue has no player yet');
  await blue1.click('#red >> text=Стать игроком');
  await blue1.click('#blue >> text=Стать игроком'); // teams are free before the start
  await host.waitForSelector('.start .go:not([disabled])');

  // each player sees the own name and team at once
  for (const [p, team, name] of [[host, 'red', 'Оля'], [red2, 'red', 'Света'], [blue1, 'blue', 'Марк']]) {
    assert.deepEqual(await p.locator('.player.self .name').allInnerTexts(), [name]);
    assert.equal(await p.locator(`#${team} .player.self`).count(), 1);
    assert.equal(await p.locator(`.nick.${team}`).count(), 1);
  }

  // settings
  assert.equal(await red1.locator('.settings input:not([disabled])').count(), 0, 'only the host changes the settings');
  await host.click('.settings >> text=6 × 6');
  await host.click('text=Текст + число');
  await red1.waitForSelector('.choice[aria-pressed=true]:has-text("6 × 6")');
  await shot(host, '02-lobby');
  await shot(red2, '03-lobby-phone');
  await host.click('.settings >> text=5 × 5');

  // levels and themes: only for a set that has them (e2e/data)
  const box = (text) => host.locator(`.settings label:has-text("${text}") input`);
  // red1 (Ukrainian too) sees what the server has
  const pool = (n) => red1.waitForSelector(`.settings p:text-is("Карток у вибраних наборах: ${n}")`);
  const seen = (p, text, on = true) => p.waitForFunction(([x, y]) => [...document.querySelectorAll('.settings label')].find((l) => l.textContent.includes(x))?.querySelector('input').checked === y, [text, on]);
  assert.equal(await host.locator('.levels').count(), 0, 'the usual set has no levels');
  await box('Рівні (тест)').check();
  await box('Обычные слова').uncheck();
  await host.waitForSelector('.mixes');
  assert.match(await host.locator('.settings').innerText(), /не більше 3 слів/);
  assert.equal(await host.locator('.mixes .choice[aria-pressed=true]').innerText(), 'як у наборах');
  await host.click('.mixes >> text=складніше');
  await box('легкі').uncheck();
  await red1.waitForSelector('.mixes .choice[aria-pressed=true]:has-text("складніше")');
  for (const [name, on] of [['легкі', false], ['середні', true], ['складні', true]]) await seen(red1, name, on);
  await pool(80);
  await host.waitForSelector('text=середні 30 %, складні 70 %');
  await shot(host, '02-levels');
  await box('середні').uncheck();
  await host.waitForSelector('.mixes', { state: 'detached' });
  assert.equal(await box('складні').isDisabled(), true, 'one level stays');
  await host.evaluate(() => document.querySelectorAll('.levels input:not(:checked)').forEach((x) => x.click())); // two clicks at once
  for (const name of ['легкі', 'середні', 'складні']) await seen(red1, name);
  await pool(120);
  assert.equal(await box('Без слів 18+ (у вибраних наборах: 5)').isChecked(), false);
  await box('Без слів 18+').check();
  await seen(red1, 'Без слів 18+');
  await pool(115);
  await box('Без слів 18+').uncheck();
  await seen(red1, 'Без слів 18+', false);
  await pool(120);
  const examples = await host.locator('.settings label.set:has-text("Рівні (тест)")').getAttribute('title');
  assert.ok(examples.length > 20 && !/лёгкое [1-5]\b/.test(examples), 'a word with the mark 18+ is an example: ' + examples);
  await box('Обычные слова').check();
  await box('Рівні (тест)').uncheck();
  await seen(red1, 'Рівні (тест)', false);
  await seen(red1, 'Обычные слова');
  assert.equal(await red1.locator('.settings .set input:checked').count(), 1);

  // own words: only their number goes to the others, and the text stays in the browser of the host
  await host.click('.own button');
  await host.waitForSelector('.own .MuiCollapse-entered'); // no person types in the first milliseconds of the animation
  await type(host, '#own', 'баобаб\nкенгуру');
  await blue1.click('text=Стать зрителем'); // a new state does not disturb the text
  await host.waitForSelector('.start .go[disabled]');
  assert.equal(await host.inputValue('#own'), 'баобаб\nкенгуру');
  await blue1.click('#blue >> text=Стать игроком');
  await host.click('.own >> text=Зберегти');
  await red1.waitForSelector('.own button:has-text("(2)")');
  await host.reload();
  await host.click('.own button');
  assert.equal(await host.inputValue('#own'), 'баобаб\nкенгуру');
  await host.fill('#own', '');
  await host.click('.own >> text=Зберегти');
  await red1.waitForSelector('.own button >> text="Свої слова"');

  // a lost connection comes back by itself, with the same player
  const room = await red1.locator('#red').innerText();
  await red1.evaluate(() => window.sockets.at(-1).close());
  await red1.waitForSelector('.lost');
  await red1.waitForSelector('.lost', { state: 'detached' });
  assert.equal(await red1.evaluate(() => window.sockets.length), 2);
  assert.equal(await red1.locator('#red').innerText(), room);
  await host.waitForSelector('.start .go:not([disabled])');

  // the game; the first team is random
  await host.click('.start .go');
  await host.waitForSelector('#board .card');
  assert.equal(await red1.locator('#board .card').count(), 25);
  assert.equal(await red1.locator('#board .card.red, #board .card.blue, #board .card.black').count(), 0, 'players do not see the key');
  assert.equal(await host.locator('#board .card.black').count(), 1);
  if (await host.locator('#red.active').count() === 0) {
    await type(blueCap, '#bar .hint input', 'перша підказка');
    await blueCap.click('#bar .go');
    await blue1.waitForSelector('#board.can-pick');
    await blue1.click('#bar .pass');
    await host.waitForSelector('#red.active');
  }
  await shot(host, '04-captain');
  const index = (sel) => host.$$eval(sel, (a) => a.map((e) => Number(e.dataset.i)));
  const red = await index('#board .card.red:not(.open)');
  await type(host, '#bar .hint input', 'зимовий вечір');
  await blue1.click('#blue .name'); // a click of another player must not disturb the field of the captain
  assert.equal(await host.inputValue('#bar .hint input'), 'зимовий вечір');
  await host.click('#hostbar >> text=Пауза'); // the text stays after a pause
  await host.waitForSelector('#bar .hint', { state: 'detached' });
  await host.click('#hostbar >> text=Продовжити');
  await host.waitForSelector('#bar .hint input');
  assert.equal(await host.inputValue('#bar .hint input'), 'зимовий вечір');
  await host.selectOption('#bar select', '1');
  await host.click('#bar .go');
  await red1.waitForSelector('#board.can-pick');
  await shot(red2, '05-guess-phone');
  for (const p of [red1, red2]) {
    const cut = await p.$$eval('.card .text', (a) => a.filter((x) => x.scrollWidth > x.parentElement.clientWidth || x.offsetHeight > x.parentElement.clientHeight).map((x) => x.textContent));
    assert.deepEqual(cut, [], 'every word is completely visible');
  }

  const card = (p, i) => p.locator(`#board .card[data-i="${i}"]`);
  await card(red1, red[0]).click();
  await red2.waitForSelector(`#board .card[data-i="${red[0]}"] .picks .dot`);
  await red1.waitForTimeout(1800);
  assert.equal(await red1.locator('.card.open').count(), 0, 'one player can not open a card');
  await card(red2, red[0]).click();
  await red1.waitForSelector(`.card.agreed[data-i="${red[0]}"]`);
  await shot(red1, '06-agreed');
  await red1.waitForSelector(`.card.open.red[data-i="${red[0]}"]`);

  // reload: the same player, the same team
  await red1.reload();
  await red1.waitForSelector('#board.can-pick');
  await Promise.all([card(red1, red[1]).click(), card(red2, red[1]).click()]);
  await host.waitForSelector('#blue.active'); // number + 1 guesses
  await blue1.waitForSelector('#flash.blue:has-text("Играет ваша команда")');
  await shot(blueCap, '07-blue-captain');

  // the black card ends the game
  await type(blueCap, '#bar .hint input', 'ночь');
  await blueCap.click('#bar .go');
  await blue1.waitForSelector('#board.can-pick');
  await card(blue1, (await index('#board .card.black'))[0]).click();
  await red1.waitForSelector('#board.over');
  assert.match(await blue1.innerText('#bar'), /Победили красные/);
  assert.equal(await red1.locator('.card.blue').count() > 0, true, 'the key is visible at the end');
  await shot(red2, '08-end-phone');
  assert.equal(await red2.locator('.player.self .name').evaluate((e) => e.scrollWidth - e.clientWidth), 0, 'the own name is cut');
  assert.equal(await red2.evaluate(() => document.documentElement.scrollWidth - innerWidth), 0, 'the page is wider than the phone');
  await red1.click('[title="Історія ходів"]');
  await shot(red1, '09-history');
  assert.equal(await red1.locator('.log li').count() >= 5, true);
  await red1.click('[role=dialog] >> text=Закрити');
  await red1.waitForSelector('[role=dialog]', { state: 'detached' });

  // a new name
  await red1.click('[title="Змінити ім’я"]');
  assert.equal(await red1.inputValue('[role=dialog] input'), 'Ігор');
  await red1.fill('[role=dialog] input', 'Ігорко');
  await red1.keyboard.press('Enter');
  await red2.waitForSelector('#red .name:text-is("Ігорко")');

  // pictures
  await host.click('.settings button:has-text("Налаштування гри")');
  await host.click('.settings >> text=Картинки');
  await host.waitForSelector('.choice[aria-pressed=true]:has-text("Картинки")');
  const first = host.locator('.settings label.number:has-text("перш") input');
  await first.fill('18'); // also a slow computer needs time for the pictures
  await first.press('Tab');
  const captain = host.locator('#set-captainTime');
  await captain.fill('11');
  await blue1.click('text=Стать зрителем'); // the settings are painted again
  await host.waitForSelector('.start .go[disabled]');
  assert.equal(await captain.inputValue(), '11', 'a typed number disappears');
  await captain.press('Tab');
  await blue1.click('#blue >> text=Стать игроком');
  await host.waitForSelector('.start .go:not([disabled])');
  // the settings are painted again while the host is in the next field or in the middle of a number
  const again = async () => { // a change of another player: a new state for everybody
    await blue1.click('text=Стать зрителем');
    await host.waitForSelector('.start .go[disabled]');
    await blue1.click('#blue >> text=Стать игроком');
    await host.waitForSelector('.start .go:not([disabled])');
  };
  await captain.focus();
  await captain.press('Control+a');
  await again();
  await host.keyboard.type('1');
  await again();
  await host.keyboard.type('2');
  assert.equal(await captain.inputValue(), '12', 'the place of the cursor is lost');
  await captain.press('Enter'); // also without leaving the field
  await red1.click('.settings button:has-text("Налаштування гри")');
  const value = (name, v) => red1.waitForFunction(([n, x]) => document.getElementById('set-' + n)?.value === x, [name, v]);
  await value('captainTime', '12');
  await captain.press('ArrowDown');
  await value('captainTime', '11');
  // two changes at once: both stay
  const both = () => host.evaluate(() => { for (const x of ['Ліміт спроб', 'Кількість кольорових']) [...document.querySelectorAll('.settings label')].find((l) => l.textContent.includes(x)).querySelector('input').click(); });
  await both();
  await seen(red1, 'Ліміт спроб', false);
  await seen(red1, 'Кількість кольорових', false);
  const set = async (name, v) => { await host.fill('#set-' + name, v); await host.press('#set-' + name, 'Tab'); };
  await set('rows', '4');
  await set('cols', '6');
  await value('rows', '4');
  await value('cols', '6');
  await host.click('.settings >> text=5 × 5');
  for (const [name, v] of [['rows', '5'], ['cols', '5'], ['firstTime', '18'], ['captainTime', '11']]) await value(name, v);
  await set('base', '31'); // too many cards: the page shows the old value again
  await host.waitForSelector('.MuiSnackbar-root:has-text("Забагато кольорових карток")');
  assert.equal(await host.inputValue('#set-base'), '8');
  await set('rows', '99'); // out of the limits: it does not go to the server
  assert.equal(await host.inputValue('#set-rows'), '5');
  await both();
  await seen(red1, 'Ліміт спроб');
  await seen(red1, 'Кількість кольорових');
  for (const p of [host, red1]) await p.evaluate(() => { window.notes.length = 0; });
  await host.click('.start .go');
  await red2.waitForSelector('.card.pic img');
  await red2.waitForFunction(() => [...document.querySelectorAll('.card img')].every((i) => i.complete && i.naturalWidth > 0), null, { timeout: 12000 });
  await shot(host, '10-pictures-captain');
  await shot(red2, '11-pictures-phone');
  // a long press shows the picture and selects nothing
  const place = await red2.locator('.card.pic').first().boundingBox();
  await red2.mouse.move(place.x + place.width / 2, place.y + place.height / 2);
  await red2.mouse.down();
  await red2.waitForSelector('.zoom img');
  await red2.mouse.up();
  await red2.waitForSelector('.zoom', { state: 'detached' });
  // the time of the captain ends: ten seconds, five ticks, a horn, the turn of the other team
  // the last seconds and the message do not change the size of the page (no scrollbars that come and go), in both panels
  const jumps = (p) => p.evaluate(async () => {
    const seen = new Set(), d = document.documentElement, end = performance.now() + 29500;
    while (performance.now() < end) {
      if (document.querySelector('.clock.last') || !document.getElementById('flash').hidden)
        seen.add([d.scrollWidth - d.clientWidth, d.scrollHeight, ...[...document.querySelectorAll('.team, .hints, #bar')].map((e) => e.scrollWidth - e.clientWidth)].join());
      await new Promise(requestAnimationFrame);
    }
    return [...seen];
  });
  const measured = Promise.all([jumps(host), jumps(red2)]).then(([computer, phone]) => ({ computer, phone }));
  await host.waitForSelector('.team .clock.last', { timeout: 18000 });
  await shot(host, '12-last-seconds');
  await host.waitForSelector('#flash:has-text("Час вийшов!")', { timeout: 9000 });
  await shot(host, '13-time-is-over');
  for (const p of [host, red1]) {
    const notes = await p.evaluate(() => window.notes);
    assert.equal(notes.filter((n) => n === 'triangle 988').length, 2, 'ticks: ' + notes);
    assert.equal(notes.filter((n) => n === 'triangle 1319').length, 6, 'last ticks: ' + notes);
    assert.equal(notes.filter((n) => n.startsWith('sawtooth')).length, 2, 'horn: ' + notes);
  }
  for (const [who, sizes] of Object.entries(await measured))
    assert.equal(sizes.length, 1, `the page changes its size (${who}): ` + sizes.slice(0, 6).join(' | '));
  assert.equal(await host.evaluate(() => document.documentElement.scrollHeight - innerHeight), 0, 'the page is higher than the window');

  // no countdown sounds for a player whose connection is lost and for a player who was removed
  await red1.context().setOffline(true);
  await host.locator('#blue .players .tools button[title="Видалити з кімнати"]').first().click({ force: true });
  await host.click('[role=dialog] button:has-text("Видалити з кімнати")');
  await blue1.waitForSelector('text=Ведущий удалил вас');
  for (const p of [host, red1, blue1]) await p.evaluate(() => { window.notes.length = 0; });
  await host.waitForFunction(() => window.notes.includes('triangle 1319'), null, { timeout: 14000 }).catch(async (e) => { for (const p of [host, red1, blue1]) console.log(await p.evaluate(() => [window.notes.join(), document.querySelector('#bar')?.innerText, [...document.querySelectorAll('.clock')].map((c) => c.textContent).join()].join(' / '))); throw e; });
  assert.deepEqual(await red1.evaluate(() => window.notes), [], 'sounds without a connection');
  assert.deepEqual(await blue1.evaluate(() => window.notes), [], 'sounds after the removal');
  await red1.context().setOffline(false);
  await host.click('#hostbar >> text=Пауза');
  await red1.waitForSelector('#board.is-paused');
  await host.click('#hostbar >> text=Закінчити гру');
  await host.click('[role=dialog] button:has-text("Скасувати")');
  await host.waitForSelector('[role=dialog]', { state: 'detached' });
  assert.equal(await host.locator('#board.is-paused').count(), 1);
  await host.click('#hostbar >> text=Закінчити гру');
  await host.click('[role=dialog] button:has-text("Закінчити гру")');
  await red1.waitForSelector('#board', { state: 'detached' });

  const gone = await open('Х', 'uk-UA');
  await gone.goto(BASE + '/r/zzzzzz');
  await gone.waitForSelector('text=Такої кімнати вже немає');
  assert.deepEqual(problems, []);
  await browser.close();
  console.log('the game works in the browser');
})().catch((e) => { console.error(e); process.exit(1); });
