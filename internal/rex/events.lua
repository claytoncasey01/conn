-- Prints Conn's own line for each root status change and clear, from every session. Ready lists
-- the terminals already running a listed tool, as Rex sends only changes. The beat is a server
-- call, as a timer keeps ticking without the server, and a failed call returns nil rather than
-- raising. A tool that has quit can leave its last status, so ready lists only a tool that is
-- still its terminal's foreground program. A program line says Claude Code started or quit in a
-- terminal. Conn puts listed and the limits above this.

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

-- A sweep keeps ready within its limits, counting the bytes so Conn never skips the line.
local function newSweep()
  return {terminals = {}, visited = 0, bytes = #'{"type":"ready","terminals":[]}'}
end

local function full(sweep)
  return sweep.visited >= maxBlocks or #sweep.terminals >= maxTerminals
end

local function add(sweep, line)
  local bytes = #rex.json.encode(line) + 1
  if sweep.bytes + bytes >= maxLineBytes then return end
  sweep.bytes = sweep.bytes + bytes
  table.insert(sweep.terminals, line)
end

local function sweepSession(sweep, session)
  local called, found = pcall(rex.call, "session.list_blocks", {session_id = session})
  if not called or found == nil then return end
  for _, block in ipairs(found.blocks or {}) do
    if full(sweep) then return end
    sweep.visited = sweep.visited + 1
    if block.block_id and block.creator_name == "com.superlogical.terminal" then
      local root = rootOf(session, block.block_id)
      if root and isListed(root) then
        local line, running = statusLine(session, block.block_id, root)
        if running then add(sweep, line) end
      end
    end
  end
end

local function runningTools()
  local sweep = newSweep()
  local called, found = pcall(rex.call, "session.list", {})
  if not called or found == nil then return sweep.terminals end
  for index, session in ipairs(found.sessions or {}) do
    if index > maxSessions or full(sweep) then break end
    sweepSession(sweep, session.session_id)
  end
  return sweep.terminals
end

local claudeIn, tracked = {}, 0

local function track(block, runsClaude)
  if claudeIn[block] == nil then
    if tracked >= maxBlocks then claudeIn, tracked = {}, 0 end
    tracked = tracked + 1
  end
  claudeIn[block] = runsClaude
end

-- An installed Claude Code is named by its version, so its path is what says claude.
local function isClaude(process)
  for _, text in ipairs({process.name or "", process.path or "", process.argv0 or ""}) do
    if string.find(string.lower(text), "claude", 1, true) then return true end
  end
  return false
end

local function sendProgram(block)
  print(rex.json.encode({type = "program", block = block}))
end

-- A terminal not heard of before may have been running Claude Code, so its first change is sent.
rex.on("terminal.process_changed", function(_, ev)
  local before, runsClaude = claudeIn[ev.block_id], isClaude(ev.payload.foreground or {})
  track(ev.block_id, runsClaude)
  if runsClaude or before ~= false then sendProgram(ev.block_id) end
end)

local function ended(_, ev)
  local before = claudeIn[ev.block_id]
  track(ev.block_id, false)
  if before ~= false then sendProgram(ev.block_id) end
end

-- Closing a terminal ends its program without a child_exited.
rex.on("terminal.child_exited", ended)
rex.on("block_closed", ended)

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
  local terminals = runningTools()
  if #terminals == 0 then terminals = nil end
  print(rex.json.encode({type = "ready", terminals = terminals}))
end)

rex.every(beatSeconds, function()
  local called, version = pcall(rex.call, "server.version")
  if not called or version == nil then return end
  print('{"type":"beat"}')
end)
