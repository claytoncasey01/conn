-- Prints Conn's own line for each root status change and clear, from every session. Ready lists
-- the terminals already running a listed tool, as Rex sends only changes. The beat is a server
-- call, as a timer keeps ticking without the server, and a failed call returns nil rather than
-- raising. A tool that has quit can leave its last status, so ready lists only a tool that is
-- still its terminal's foreground program. Conn puts listed and the limits above this.

local function hasRoot(ids)
  local found = false
  for _, id in ipairs(ids or {}) do found = found or id == "" end
  return found
end

local function isListed(record)
  return listed[record.app or record.effective_app or ""] == true
end

local function folderOf(session, block)
  local called, found = pcall(rex.call, "block.method",
    {session_id = session, block_id = block, method = "pwd"})
  if not called or found == nil then return nil end
  return found.pwd
end

local function foregroundOf(session, block)
  local called, found = pcall(rex.call, "block.method",
    {session_id = session, block_id = block, method = "process"})
  if not called or found == nil then return nil end
  return found.foreground
end

-- A listed tool's line says whether it is still the terminal's foreground program, and its folder.
local function statusLine(session, block, record)
  local line = {type = "status", block = block, record = record}
  if not isListed(record) then return line, false end
  if record.msg then record.msg = string.sub(record.msg, 1, maxMessageBytes) end
  local foreground = foregroundOf(session, block)
  local owner = record.owner or {}
  local running = foreground ~= nil and foreground.pid == owner.pid
  if running then line.cwd = foreground.cwd end
  line.pwd = folderOf(session, block)
  return line, running
end

local function rootOf(session, block)
  local called, found = pcall(rex.call, "block.method",
    {session_id = session, block_id = block, method = "program_status"})
  if not called or found == nil then return nil end
  for _, record in ipairs(found.records or {}) do
    if (record.id or "") == "" then return record end
  end
  return nil
end

local function terminalsIn(session, terminals, visited)
  local called, found = pcall(rex.call, "session.list_blocks", {session_id = session})
  if not called or found == nil then return visited end
  for _, block in ipairs(found.blocks or {}) do
    if visited >= maxBlocks or #terminals >= maxTerminals then return visited end
    visited = visited + 1
    if block.block_id and block.creator_name == "com.superlogical.terminal" then
      local root = rootOf(session, block.block_id)
      if root and isListed(root) then
        local line, running = statusLine(session, block.block_id, root)
        if running then table.insert(terminals, line) end
      end
    end
  end
  return visited
end

local function runningTools()
  local terminals, visited = {}, 0
  local called, found = pcall(rex.call, "session.list", {})
  if not called or found == nil then return terminals end
  for _, session in ipairs(found.sessions or {}) do
    visited = terminalsIn(session.session_id, terminals, visited)
  end
  return terminals
end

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
