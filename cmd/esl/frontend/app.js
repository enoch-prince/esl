const portSelect = document.getElementById('port');
const refreshButton = document.getElementById('refresh');
const connectButton = document.getElementById('connect');
const baudInput = document.getElementById('baud');
const output = document.getElementById('output');
const lines = [];
let eventCursor = 0;
let sessionState = null;
let polling = false;
let autoScroll = true;
let preferencesPending = false;
let serialOptionsInitialized = false;
let localError = '';
let portNotice = '';
let portRefreshInProgress = false;
let portsLoaded = false;
let portListSignature = '';
let manualPortRefreshInProgress = false;

async function api(path, body) {
  const options = body === undefined
    ? { method: 'GET' }
    : { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) };
  const response = await fetch(path, options);
  const result = await response.json();
  if (!response.ok) throw new Error(result.error || `Request failed (${response.status})`);
  if (options.method === 'POST') localError = '';
  return result;
}

function showMessage(message, isError = false) {
  localError = isError ? message : '';
  const statusMessage = document.getElementById('statusMessage');
  statusMessage.textContent = message;
  statusMessage.classList.toggle('error-text', isError);
}

async function refreshPorts(manual = false) {
  if (sessionState && ['Connected', 'Connecting'].includes(sessionState.status)) return;
  if (portRefreshInProgress) return;
  portRefreshInProgress = true;
  if (manual) {
    manualPortRefreshInProgress = true;
    refreshButton.disabled = true;
  }
  const previous = portSelect.value;
  try {
    const result = await api('/api/ports');
    const signature = JSON.stringify(result.ports);
    if (!portsLoaded || signature !== portListSignature) {
      portSelect.replaceChildren();
      if (!result.ports.length) {
        portSelect.add(new Option('No serial ports found', ''));
      } else {
        portSelect.add(new Option('Select a port…', ''));
        for (const port of result.ports) {
          const identity = port.vid && port.pid ? ` · ${port.vid}:${port.pid}` : '';
          const description = port.product ? ` — ${port.product}` : '';
          const serial = port.serialNumber ? ` · SN ${port.serialNumber}` : '';
          portSelect.add(new Option(`${port.name}${identity}${serial}${description}`, port.name));
        }
      }
      portListSignature = signature;
      portsLoaded = true;
      if (result.ports.some(port => port.name === previous)) portSelect.value = previous;
      else portSelect.value = '';
    }
    portNotice = result.ports.length
      ? ''
      : 'No serial ports found. Connect a device and refresh.';
    portSelect.disabled = result.ports.length === 0;
    updateConnectButton();
  } catch (error) {
    if (!portsLoaded) {
      portSelect.replaceChildren(new Option('Could not load ports', ''));
      portSelect.disabled = true;
    }
    portNotice = `Could not refresh serial ports: ${error.message}`;
  } finally {
    portRefreshInProgress = false;
    if (manual) {
      manualPortRefreshInProgress = false;
      refreshButton.disabled = false;
    }
    updateConnectButton();
  }
}

function updateConnectButton() {
  if (!sessionState || sessionState.status === 'Idle' || sessionState.status === 'Error' || sessionState.status === 'Released') {
    const hasPort = Boolean(portSelect.value);
    connectButton.textContent = sessionState && sessionState.status === 'Released' ? 'Resume' : 'Connect';
    connectButton.disabled = !hasPort;
    return;
  }
  if (sessionState.status === 'Connected') {
    connectButton.textContent = 'Disconnect';
    connectButton.disabled = false;
    return;
  }
  if (sessionState.status === 'Connecting') {
    connectButton.textContent = 'Connecting…';
    connectButton.disabled = true;
    return;
  }
  if (sessionState.status === 'Ambiguous' && portSelect.value && portSelect.value !== sessionState.port) {
    connectButton.textContent = 'Connect selected port';
    connectButton.disabled = false;
    return;
  }
  connectButton.textContent = 'Cancel reconnect';
  connectButton.disabled = false;
}

function updateState(state) {
  sessionState = state;
  document.getElementById('connectionState').textContent = state.status;
  const message = localError || (state.status === 'Idle' ? portNotice : '') || state.message || '';
  document.getElementById('statusMessage').textContent = message;
  document.getElementById('statusMessage').classList.toggle('error-text', Boolean(localError) || portNotice.startsWith('Could not refresh') || state.status === 'Error' || state.loggerStatus.startsWith('Error'));
  document.getElementById('statusDot').className = `status-dot ${state.status.toLowerCase().replaceAll(' ', '-')}`;
  const identity = state.vid && state.pid ? ` · ${state.vid}:${state.pid}` : '';
  document.getElementById('statusPort').textContent = state.port ? `${state.port}${identity}` : '—';
  document.getElementById('statusBaud').textContent = state.baud ? Number(state.baud).toLocaleString() : '—';
  document.getElementById('statusBytes').textContent = `${Number(state.bytes).toLocaleString()} bytes`;
  document.getElementById('statusLines').textContent = `${Number(state.lines).toLocaleString()} lines`;
  document.getElementById('statusResets').textContent = Number(state.resets).toLocaleString();
  document.getElementById('statusDuration').textContent = formatDuration(state.elapsedSeconds);
  document.getElementById('statusLogger').textContent = state.loggerStatus;
  document.getElementById('statusFile').textContent = state.logFile
    ? `${state.logFile} · ${formatBytes(state.logBytes)}`
    : 'No log file';
  document.getElementById('logStatus').textContent = state.logFile
    ? `${state.loggerStatus} · ${state.logFolder}\\${state.logFile}`
    : state.loggerStatus;
  if (!preferencesPending) {
    document.getElementById('logging').checked = state.loggingEnabled;
    document.getElementById('autoReconnect').checked = state.autoReconnect;
  }
  if (!serialOptionsInitialized || state.status === 'Connected') {
    if (!serialOptionsInitialized) baudInput.value = String(state.baud || 115200);
    document.getElementById('openPolicy').value = state.openPolicy || 'hold-low';
    document.getElementById('resetLine').value = (state.resetLine || 'RTS').toUpperCase();
    serialOptionsInitialized = true;
  }

  const connected = state.status === 'Connected';
  const connecting = state.status === 'Connecting';
  if (connected && !Array.from(portSelect.options).some(option => option.value === state.port)) {
    portSelect.add(new Option(state.port, state.port));
  }
  if (connected && state.port) portSelect.value = state.port;
  portSelect.disabled = connected || connecting || !portsLoaded ||
    !Array.from(portSelect.options).some(option => option.value);
  refreshButton.disabled = connected || connecting || manualPortRefreshInProgress;
  baudInput.disabled = connected || connecting;
  document.getElementById('openPolicy').disabled = connected || connecting;
  document.getElementById('resetLine').disabled = connected || connecting;
  document.getElementById('logging').disabled = false;
  document.getElementById('sendInput').disabled = !connected;
  document.getElementById('ending').disabled = !connected;
  document.getElementById('send').disabled = !connected;
  document.getElementById('reset').disabled = !connected;
  document.getElementById('boot').disabled = !connected || state.resetLine === 'DTR';
  document.getElementById('boot').title = state.resetLine === 'DTR'
    ? 'Boot is unavailable when DTR is configured as the reset line'
    : connected ? 'Run the ESP-style bootloader sequence' : 'Connect to enable Boot';
  document.getElementById('release').disabled = !connected;
  document.getElementById('dtr').disabled = !connected;
  document.getElementById('rts').disabled = !connected;
  document.getElementById('dtr').checked = state.dtr;
  document.getElementById('rts').checked = state.rts;
  updateConnectButton();

  let linesChanged = false;
  for (const event of state.events) {
    if (event.id <= eventCursor) continue;
    eventCursor = event.id;
    lines.push(event);
    if (lines.length > 2000) lines.shift();
    linesChanged = true;
  }
  if (state.nextEventID > eventCursor) eventCursor = state.nextEventID;
  if (linesChanged) renderLines();
}

function formatDuration(seconds) {
  const value = Number(seconds) || 0;
  const hours = Math.floor(value / 3600);
  const minutes = Math.floor((value % 3600) / 60);
  const remainder = value % 60;
  return hours
    ? `${String(hours).padStart(2, '0')}:${String(minutes).padStart(2, '0')}:${String(remainder).padStart(2, '0')}`
    : `${String(minutes).padStart(2, '0')}:${String(remainder).padStart(2, '0')}`;
}

function formatBytes(bytes) {
  const value = Number(bytes) || 0;
  if (value < 1024) return `${value} B`;
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KB`;
  return `${(value / (1024 * 1024)).toFixed(1)} MB`;
}

function renderLines() {
  const filter = document.getElementById('filter').value.toLocaleLowerCase();
  const showTimes = document.getElementById('timestamps').checked;
  const useHex = document.getElementById('hex').checked;
  const visible = lines.filter(line => line.text.toLocaleLowerCase().includes(filter));
  const wasAtBottom = output.scrollHeight - output.scrollTop - output.clientHeight < 48;
  output.replaceChildren();
  if (!visible.length) {
    const empty = document.createElement('p');
    empty.className = 'empty-state';
    empty.textContent = lines.length ? 'No lines match this filter.' : 'No serial data yet. Connect to a port to start monitoring.';
    output.append(empty);
    return;
  }
  for (const line of visible) {
    const row = document.createElement('div');
    row.className = 'output-line';
    if (showTimes && line.timestamp) {
      const timestamp = document.createElement('time');
      timestamp.className = 'timestamp';
      timestamp.textContent = new Date(line.timestamp).toLocaleTimeString();
      row.append(timestamp);
    }
    const text = document.createElement('span');
    text.className = 'line-text';
    text.textContent = useHex && line.hex
      ? (line.hex.match(/.{1,2}/g) || []).join(' ').toUpperCase()
      : line.text;
    row.append(text);
    output.append(row);
  }
  if (autoScroll && wasAtBottom) output.scrollTop = output.scrollHeight;
}

async function pollState() {
  if (polling) return;
  polling = true;
  try {
    const state = await api(`/api/state?after=${eventCursor}`);
    updateState(state);
  } catch (error) {
    showMessage(error.message, true);
  } finally {
    polling = false;
  }
}

async function connectOrDisconnect() {
  const ambiguousSelection = sessionState && sessionState.status === 'Ambiguous' &&
    portSelect.value && portSelect.value !== sessionState.port;
  if (sessionState && (['Connected', 'Waiting for device', 'Port busy'].includes(sessionState.status) ||
      (sessionState.status === 'Ambiguous' && !ambiguousSelection))) {
    try {
      updateState(await api('/api/disconnect', {}));
    } catch (error) {
      showMessage(error.message, true);
    }
    return;
  }
  const port = portSelect.value;
  const baud = Number(baudInput.value);
  if (!port) {
    showMessage('Select a serial port before connecting.', true);
    return;
  }
  if (!Number.isInteger(baud) || baud < 50 || baud > 4000000) {
    showMessage('Enter a whole-number baud rate from 50 to 4000000.', true);
    baudInput.focus();
    return;
  }
  connectButton.disabled = true;
  connectButton.textContent = 'Connecting…';
  showMessage(`Opening ${port} at ${baud.toLocaleString()} baud…`);
  try {
    await api('/api/connect', {
      port,
      baud,
      openPolicy: document.getElementById('openPolicy').value,
      resetLine: document.getElementById('resetLine').value,
    });
    await pollState();
  } catch (error) {
    await pollState();
    showMessage(error.message, true);
    updateConnectButton();
  }
}

async function sendCommand() {
  const input = document.getElementById('sendInput');
  if (!input.value) return;
  try {
    await api('/api/send', {
      text: input.value,
      ending: document.getElementById('ending').value,
    });
    input.value = '';
    input.focus();
    await pollState();
  } catch (error) {
    showMessage(error.message, true);
  }
}

async function runAction(action) {
  try {
    await api('/api/action', { action });
    await pollState();
  } catch (error) {
    showMessage(error.message, true);
  }
}

document.getElementById('refresh').addEventListener('click', () => refreshPorts(true));
portSelect.addEventListener('change', updateConnectButton);
document.getElementById('connect').addEventListener('click', connectOrDisconnect);
document.getElementById('send').addEventListener('click', sendCommand);
document.getElementById('sendInput').addEventListener('keydown', event => {
  if (event.key === 'Enter') sendCommand();
});
document.getElementById('reset').addEventListener('click', () => runAction('reset'));
document.getElementById('boot').addEventListener('click', () => runAction('boot'));
document.getElementById('release').addEventListener('click', () => runAction('release'));
document.getElementById('clear').addEventListener('click', () => {
  lines.length = 0;
  renderLines();
});
document.getElementById('latest').addEventListener('click', () => {
  autoScroll = true;
  output.scrollTop = output.scrollHeight;
});
output.addEventListener('scroll', () => {
  autoScroll = output.scrollHeight - output.scrollTop - output.clientHeight < 48;
});
for (const id of ['filter', 'timestamps', 'hex']) {
  document.getElementById(id).addEventListener(id === 'filter' ? 'input' : 'change', renderLines);
}
document.getElementById('search').addEventListener('keydown', event => {
  if (event.key !== 'Enter') return;
  const query = event.currentTarget.value.toLocaleLowerCase();
  if (!query) return;
  const filter = document.getElementById('filter').value.toLocaleLowerCase();
  const visible = lines.filter(line => line.text.toLocaleLowerCase().includes(filter));
  const index = visible.findIndex(line => line.text.toLocaleLowerCase().includes(query));
  document.getElementById('searchStatus').textContent = index < 0
    ? 'No matching line in the current scrollback.'
    : `Match found in line ${index + 1}.`;
  if (index >= 0) output.children[index].scrollIntoView({ block: 'center' });
});
document.getElementById('logging').addEventListener('change', async event => {
  preferencesPending = true;
  try {
    updateState(await api('/api/logging', { enabled: event.currentTarget.checked }));
  } catch (error) {
    showMessage(error.message, true);
    await pollState();
  } finally {
    preferencesPending = false;
  }
});
document.getElementById('autoReconnect').addEventListener('change', async event => {
  preferencesPending = true;
  try {
    updateState(await api('/api/reconnect', { enabled: event.currentTarget.checked }));
  } catch (error) {
    showMessage(error.message, true);
    await pollState();
  } finally {
    preferencesPending = false;
  }
});
for (const [id, line] of [['dtr', 'dtr'], ['rts', 'rts']]) {
  document.getElementById(id).addEventListener('change', async event => {
    try {
      updateState(await api('/api/line', { line, value: event.currentTarget.checked }));
    } catch (error) {
      showMessage(error.message, true);
      await pollState();
    }
  });
}
document.getElementById('resetLine').addEventListener('change', () => {
  const boot = document.getElementById('boot');
  const connected = sessionState && sessionState.status === 'Connected';
  boot.disabled = !connected || document.getElementById('resetLine').value === 'DTR';
});

refreshPorts();
pollState();
setInterval(pollState, 300);
setInterval(() => {
  if (!sessionState || !['Connected', 'Connecting'].includes(sessionState.status)) refreshPorts();
}, 2000);
