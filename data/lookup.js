(function () {
  var form = document.querySelector('.lookup');
  var input = form.elements.namedItem('name');
  form.querySelector('button[type=submit]').hidden = true;

  // Replace the page instead of adding one, so "back" does not step through
  // every IV that was tried.
  function reload() {
    if (input.value.trim()) {
      var query = new URLSearchParams(new FormData(form));
      // Another Pokémon starts with all its forms, no CP and not as a shadow.
      if (input.value !== input.defaultValue) {
        ['form', 'cp', 'mode', 'purified'].forEach(function (field) { query.delete(field); });
      }
      location.replace(form.getAttribute('action') + '?' + query);
    }
  }

  // The name field changes on "done" or when it is left, not on every letter.
  form.addEventListener('change', reload);
  form.addEventListener('submit', function (event) {
    event.preventDefault();
    if (!input.value.trim()) input.blur(); // "done" on an empty field
    reload();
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
      reload();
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

  // A change loads a new page, so the open cards and the position are carried
  // over to it, for as long as it is the same Pokémon. Storage can be refused.
  var cards = Array.from(document.querySelectorAll('.mon'));
  try {
    var kept = JSON.parse(sessionStorage.getItem('view'));
    if (kept && kept.name === input.defaultValue) {
      cards.forEach(function (card) { card.open = kept.open.includes(card.dataset.card); });
      scrollTo(0, kept.top);
    }
  } catch (error) {}
  addEventListener('pagehide', function () {
    var open = cards.filter(function (card) { return card.open; }).map(function (card) { return card.dataset.card; });
    try {
      sessionStorage.setItem('view', JSON.stringify({ name: input.defaultValue, open: open, top: scrollY }));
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
  document.querySelectorAll('.copy').forEach(function (button) {
    var timer, text = button.querySelector('span');
    function show(label, ok) {
      clearTimeout(timer);
      text.textContent = label;
      button.classList.toggle('done', ok);
      timer = setTimeout(function () {
        text.textContent = button.dataset.tag;
        button.classList.remove('done');
      }, 1200);
    }
    button.addEventListener('click', function () {
      copy(button.dataset.tag).then(function () { show('Copied ✓', true); }, function () { show('Copy failed', false); });
    });
  });
})();
