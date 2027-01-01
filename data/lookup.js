(function () {
  var form = document.querySelector('.lookup');
  var input = form.elements.namedItem('name');
  form.querySelector('button[type=submit]').hidden = true;

  // A change fetches the page for the new address and takes over what differs,
  // so the fields, the open cards and the position stay as they are. Without a
  // reply the browser goes to the address instead.
  var pending; // the address being fetched
  function reload(changed) {
    open([]); // the suggestions
    if (!input.value.trim()) return;
    var query = new URLSearchParams(new FormData(form));
    // Another Pokémon starts with all its forms, no CP and not as a shadow.
    if (input.value !== input.defaultValue) {
      ['form', 'cp', 'mode', 'purified'].forEach(function (field) { query.delete(field); });
    }
    var address = form.getAttribute('action') + '?' + query;
    if (address === pending) return; // "done" is both a change and a submit
    pending = address;
    document.querySelector('.results').classList.add('busy');
    // The name of the field is only for the statistics.
    fetch(address, { headers: { Changed: changed } }).then(function (reply) {
      if (!reply.ok) throw new Error(reply.status);
      return reply.text();
    }).then(function (html) {
      if (address !== pending) return; // something else has changed since
      show(new DOMParser().parseFromString(html, 'text/html'));
      // Not a new entry, so "back" does not step through every IV tried.
      history.replaceState(null, '', address);
      pending = null;
    }).catch(function () {
      if (address === pending) location.replace(address);
    });
  }

  // Takes over from the fetched page what a change can alter.
  function show(page) {
    var next = page.querySelector('.lookup');
    function take(selector, property) {
      var from = next.querySelector(selector)[property], to = form.querySelector(selector);
      if (to[property] !== from) to[property] = from;
    }
    var name = next.elements.namedItem('name').defaultValue, same = name === input.defaultValue;
    input.defaultValue = name;
    // A field that is being typed in is left alone.
    if (document.activeElement !== input) input.value = name;
    if (document.activeElement !== form.elements.namedItem('cp')) take('.cp input', 'value');
    take('.cp input', 'className');
    take('.cp span', 'innerHTML');
    take('.about', 'innerHTML');
    take('.form', 'hidden');
    take('.form select', 'innerHTML');
    take('.toggles', 'hidden');
    take('.toggles [name=mode]', 'checked');
    take('.purify', 'hidden');
    take('.purify input', 'checked');
    take('.purified', 'hidden');

    var results = page.querySelector('.results');
    if (same) openCards(results, openedCards());
    results.classList.add('fresh');
    document.querySelector('.results').replaceWith(results);
    document.title = page.title;
  }

  // The name field changes on "done" or when it is left, not on every letter.
  form.addEventListener('change', function (event) { reload(event.target.name); });
  form.addEventListener('submit', function (event) {
    event.preventDefault();
    var field = document.activeElement;
    field.blur(); // puts the keyboard away
    reload(field.name || 'name');
  });

  // Our own dropdown: iOS shows a datalist above the keyboard instead. Without
  // this script the field still has the datalist.
  var names = Array.from(document.querySelectorAll('#names option'), function (o) { return o.value; });
  var list = form.querySelector('.suggestions');
  input.removeAttribute('list');

  // So that "mrmime" finds "Mr. Mime" and "flabebe" finds "Flabébé".
  function plain(text) {
    return text.normalize('NFD').toLowerCase().replace(/♀/g, 'f').replace(/♂/g, 'm').replace(/[^a-z0-9]/g, '');
  }

  // The list hangs from the field, which is square at the bottom while it is open.
  function open(rows) {
    list.replaceChildren.apply(list, rows);
    input.classList.toggle('open', rows.length > 0);
  }

  // A name with the typed letters in bold.
  function suggestion(name, typed) {
    var end = 1;
    while (end < name.length && plain(name.slice(0, end)).length < typed.length) end++;
    var bold = document.createElement('b');
    bold.textContent = name.slice(0, end);
    var button = document.createElement('button');
    button.type = 'button';
    button.append(bold, name.slice(end));
    button.addEventListener('click', function () {
      input.value = name;
      input.blur();
      reload('name');
    });
    return button;
  }

  input.addEventListener('input', function () {
    var typed = plain(input.value);
    var found = typed ? names.filter(function (n) { return plain(n).startsWith(typed); }).slice(0, 5) : [];
    var rows = found.map(function (name) { return suggestion(name, typed); });
    if (typed && !rows.length) {
      var none = document.createElement('p');
      none.textContent = 'No Pokémon by that name';
      rows = [none];
    }
    open(rows);
  });

  // Keep the field focused while a suggestion is tapped. Leaving it would
  // reload with the half-typed name before the tap arrives.
  list.addEventListener('mousedown', function (event) { event.preventDefault(); });
  // Left empty, the field gets back the name the page was loaded with.
  input.addEventListener('blur', function () {
    open([]);
    if (!input.value.trim()) input.value = input.defaultValue;
  });

  // A tap on the field empties it, ready for a new name. Not when it is already
  // being typed in, where a tap only moves the cursor.
  input.addEventListener('mousedown', function () {
    if (document.activeElement !== input) input.value = '';
  });

  function openedCards() {
    return Array.from(document.querySelectorAll('.mon[open]'), function (card) { return card.dataset.card; });
  }
  function openCards(within, names) {
    within.querySelectorAll('.mon').forEach(function (card) { card.open = names.includes(card.dataset.card); });
  }

  // The open cards and the position also survive a reload and the way back from
  // PvPoke, for as long as it is the same Pokémon. Storage can be refused.
  try {
    var kept = JSON.parse(sessionStorage.getItem('view'));
    if (kept && kept.name === input.defaultValue) {
      openCards(document, kept.open);
      scrollTo(0, kept.top);
    }
  } catch (error) {}
  addEventListener('pagehide', function () {
    try {
      sessionStorage.setItem('view', JSON.stringify({ name: input.defaultValue, open: openedCards(), top: scrollY }));
    } catch (error) {}
  });

  // The buttons that copy a nickname.
  function copy(text) {
    function fallback() { // for pages not served over https
      var area = document.createElement('textarea');
      area.value = text;
      document.body.appendChild(area);
      area.select();
      var ok = document.execCommand('copy');
      area.remove();
      return ok ? Promise.resolve() : Promise.reject();
    }
    return navigator.clipboard ? navigator.clipboard.writeText(text).catch(fallback) : fallback();
  }
  function copyFrom(button) {
    var text = button.querySelector('span');
    function say(label, ok) {
      clearTimeout(button.timer);
      text.textContent = label;
      button.classList.toggle('done', ok);
      button.timer = setTimeout(function () {
        text.textContent = button.dataset.tag;
        button.classList.remove('done');
      }, 1200);
    }
    copy(button.dataset.tag).then(function () { say('Copied ✓', true); }, function () { say('Copy failed', false); });
  }

  // On the document, as the cards are replaced when something changes.
  document.addEventListener('click', function (event) {
    var button = event.target.closest('.copy'), summary = event.target.closest('.mon summary');
    if (button) copyFrom(button);
    // Only a card opened by a tap unfolds, not one that is opened again above.
    if (summary) summary.parentNode.classList.toggle('unfold', !summary.parentNode.open);
  });
  // iOS shows the :active styles only on a page that listens for touches.
  document.addEventListener('touchstart', function () {}, { passive: true });
})();
