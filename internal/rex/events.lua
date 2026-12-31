-- Prints Conn's own line for each root status change and clear, from every session. Ready lists
-- the terminals already running a listed tool, as Rex sends only changes. The beat is a server
-- call, as a timer keeps ticking without the server, and a failed call returns nil rather than
-- raising. A tool that has quit can leave its last status, so ready lists only a tool that is
-- still its terminal's foreground program. A program line says Claude Code started or quit in a
-- terminal, and a servers line lists a terminal's local servers. Conn puts listed and the limits
-- above this.

local function hasRoot(ids)
  local found = false
  for index, id in ipairs(ids or {}) do
    if index > maxRecords then break end
    found = found or id == ""
  end
  return found
end

local function appOf(record)
  if record.app ~= nil and record.app ~= "" then return record.app end
  return record.effective_app or ""
end

local function isListed(record)
  return listed[appOf(record)] == true
end

-- Cuts before a UTF-8 continuation byte would split a character.
local function clipped(text)
  if text == nil or #text <= maxMessageBytes then return text end
  local cut = maxMessageBytes
  for _ = 1, 3 do
    local byte = string.byte(text, cut + 1)
    if byte < 128 or byte >= 192 then break end
    cut = cut - 1
  end
  return string.sub(text, 1, cut)
end

-- Only what Conn reads is sent, so a line's size is bounded.
local function sentRecord(record)
  local owner = nil
  if record.owner then owner = {pid = record.owner.pid, name = record.owner.name} end
  return {
    state = record.state, kind = record.kind, msg = clipped(record.msg), app = record.app,
    effective_app = record.effective_app, updated_at = record.updated_at, owner = owner,
  }
end

local function blockMethod(session, block, method)
  local called, found = pcall(rex.call, "block.method",
    {session_id = session, block_id = block, method = method})
  if not called then return nil end
  return found
end

-- A listed tool's line says whether it is still the terminal's foreground program, and its folder.
local function statusLine(session, block, record)
  local line = {type = "status", block = block, record = sentRecord(record)}
  if not isListed(record) then return line, false end
  local process = blockMethod(session, block, "process") or {}
  local foreground, owner = process.foreground, record.owner or {}
  local running = foreground ~= nil and owner.pid ~= nil and foreground.pid == owner.pid
  if running and foreground.cwd ~= "" then line.cwd = foreground.cwd end
  if line.cwd == nil then line.pwd = (blockMethod(session, block, "pwd") or {}).pwd end
  return line, running
end

local function rootOf(session, block)
  local found = blockMethod(session, block, "program_status") or {}
  for index, record in ipairs(found.records or {}) do
    if index > maxRecords then return nil end
    if (record.id or "") == "" then return record end
  end
  return nil
end

local function terminalsIn(terminals, visited, session)
  local called, found = pcall(rex.call, "session.list_blocks", {session_id = session})
  if not called or found == nil then return visited end
  for _, block in ipairs(found.blocks or {}) do
    if visited >= maxBlocks then break end
    visited = visited + 1
    if block.block_id and block.creator_name == "com.superlogical.terminal" then
      table.insert(terminals, {session = session, block = block.block_id})
    end
  end
  return visited
end

local function openTerminals()
  local terminals, visited = {}, 0
  local called, found = pcall(rex.call, "session.list", {})
  if not called or found == nil then return terminals end
  for index, session in ipairs(found.sessions or {}) do
    if index > maxSessions or visited >= maxBlocks then break end
    visited = terminalsIn(terminals, visited, session.session_id)
  end
  return terminals
end

-- Kept within ready's limits, counting the bytes so Conn never skips the line.
local function runningTools(terminals)
  local lines, bytes = {}, #'{"type":"ready","terminals":[]}'
  for _, at in ipairs(terminals) do
    if #lines >= maxTerminals then break end
    local root = rootOf(at.session, at.block)
    if root and isListed(root) then
      local line, running = statusLine(at.session, at.block, root)
      local added = #rex.json.encode(line) + 1
      if running and bytes + added < maxLineBytes then
        bytes = bytes + added
        table.insert(lines, line)
      end
    end
  end
  return lines
end

-- The addresses a browser on this machine reaches as localhost.
local reachable = {["127.0.0.1"] = true, ["::1"] = true, ["0.0.0.0"] = true, ["::"] = true}

-- A server listening on both IPv4 and IPv6 is listed by Rex twice.
local function serversOf(found)
  local servers, seen = {}, {}
  for index, port in ipairs(found.ports or {}) do
    if index > maxPorts or #servers >= maxServers then break end
    local key = port.port .. " " .. (port.pid or "")
    local opens = port.pid and port.protocol == "tcp" and reachable[port.address]
    if opens and not seen[key] then
      seen[key] = true
      table.insert(servers, {port = port.port, pid = port.pid})
    end
  end
  return servers
end

local function sendServers(block, servers)
  if #servers == 0 then servers = nil end
  print(rex.json.encode({type = "servers", block = block, servers = servers}))
end

local function sendRunningServers(terminals)
  local sent = 0
  for _, at in ipairs(terminals) do
    if sent >= maxServerTerminals then return end
    local servers = serversOf(blockMethod(at.session, at.block, "ports") or {})
    if #servers > 0 then
      sendServers(at.block, servers)
      sent = sent + 1
    end
  end
end

rex.on("terminal.ports_changed", function(_, ev)
  sendServers(ev.block_id, serversOf(ev.payload))
end)

-- The pid of the Claude Code in each terminal's foreground, or none.
local none = 0
local claudeIn, tracked = {}, 0

-- An installed Claude Code is named by its version, so its path is what says claude.
local function claudePID(process)
  for _, text in ipairs({process.name or "", process.path or "", process.argv0 or ""}) do
    if string.find(string.lower(text), "claude", 1, true) then return process.pid or none end
  end
  return none
end

-- A terminal not heard of before may have been running Claude Code, so its first change is sent.
local function programChanged(block, pid)
  local before = claudeIn[block]
  if before == pid then return end
  if before == nil then
    if tracked >= maxBlocks then claudeIn, tracked = {}, 0 end
    tracked = tracked + 1
  end
  claudeIn[block] = pid
  print(rex.json.encode({type = "program", block = block}))
end

rex.on("terminal.process_changed", function(_, ev)
  programChanged(ev.block_id, claudePID(ev.payload.foreground or {}))
end)

rex.on("terminal.child_exited", function(_, ev) programChanged(ev.block_id, none) end)

-- Closing a terminal ends its programs without a child_exited or a ports_changed.
rex.on("block_closed", function(_, ev)
  programChanged(ev.block_id, none)
  sendServers(ev.block_id, {})
end)

rex.on("terminal.program_status_changed", function(ctx, ev)
  if (ev.payload.id or "") ~= "" then return end
  local line = statusLine(ctx.session_id, ev.block_id, ev.payload.record)
  print(rex.json.encode(line))
end)

rex.on("terminal.program_status_removed", function(ctx, ev)
  if not hasRoot(ev.payload.ids) then return end
  print(rex.json.encode({type = "cleared", block = ev.block_id}))
end)

rex.after(0, function()
  local terminals = openTerminals()
  local tools = runningTools(terminals)
  if #tools == 0 then tools = nil end
  print(rex.json.encode({type = "ready", terminals = tools}))
  sendRunningServers(terminals)
end)

rex.every(beatSeconds, function()
  local called, version = pcall(rex.call, "server.version")
  if not called or version == nil then return end
  print('{"type":"beat"}')
end)
