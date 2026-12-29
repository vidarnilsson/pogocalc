(function () {
  var form = document.querySelector('.lookup');
  var input = form.elements.namedItem('name');
  form.querySelector('button[type=submit]').hidden = true;

  // Replace the page instead of adding one, so "back" does not step through
  // every IV that was tried.
  function reload() {
    if (input.value.trim()) {
      var query = new URLSearchParams(new FormData(form));
      // Another Pokémon starts with all its forms and no CP.
      if (input.value !== input.defaultValue) {
        query.delete('form');
        query.delete('cp');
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

  input.addEventListener('input', function () {
    var typed = plain(input.value);
    var found = typed ? names.filter(function (n) { return plain(n).startsWith(typed); }).slice(0, 5) : [];
    list.replaceChildren.apply(list, found.map(function (name) {
      var button = document.createElement('button');
      button.type = 'button';
      button.textContent = name;
      button.addEventListener('click', function () {
        input.value = name;
        reload();
      });
      return button;
    }));
  });

  // Keep the field focused while a suggestion is tapped. Leaving it would
  // reload with the half-typed name before the tap arrives.
  list.addEventListener('mousedown', function (event) { event.preventDefault(); });
  // Left empty, the field gets back the name the page was loaded with.
  input.addEventListener('blur', function () {
    list.replaceChildren();
    if (!input.value.trim()) input.value = input.defaultValue;
  });

  // A tap on the field empties it, ready for a new name. Not when it is already
  // being typed in, where a tap only moves the cursor.
  input.addEventListener('mousedown', function () {
    if (document.activeElement !== input) input.value = '';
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
    var timer;
    function show(label, ok) {
      clearTimeout(timer);
      button.textContent = label;
      button.classList.toggle('done', ok);
      timer = setTimeout(function () {
        button.textContent = button.dataset.tag;
        button.classList.remove('done');
      }, 1200);
    }
    button.addEventListener('click', function () {
      copy(button.dataset.tag).then(function () { show('Copied ✓', true); }, function () { show('Copy failed', false); });
    });
  });
})();
