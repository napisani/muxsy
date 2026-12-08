-- The topology muxsy reads, in one call: every session's view and, for each
-- block in a window's tiled layer, its terminal's size and processes. A
-- floating layer is a popup, as tmux's are, so its blocks are no panes.
-- With rex.args.session_id set, only that session.
local terminal = "com.superlogical.terminal"
local only = rex.args.session_id

local function blocks_of(node, into)
  if node == nil then return end
  if node.block_id ~= nil then
    into[#into + 1] = node.block_id
  elseif node.split ~= nil then
    blocks_of(node.split.before, into)
    blocks_of(node.split.after, into)
  end
end

local listed, err = rex.call("session.list", {})
if listed == nil then error(err, 0) end
local sessions = {}
for _, s in ipairs(listed.sessions or {}) do
  if only == nil or s.session_id == only then
    -- Reading a session's view needs the connection attached to it, which
    -- attaching answers with. A session destroyed since it was listed is
    -- left out.
    local attached = rex.call("session.attach", { session_id = s.session_id })
    local view = attached and attached.view
    if view ~= nil then
      local blocks = {}
      for _, window in ipairs(view.windows or {}) do
        for _, layer in ipairs(window.layers or {}) do
          if layer.kind == "tiled" then
            local ids = {}
            blocks_of(layer.layout, ids)
            for _, id in ipairs(ids) do
              local call = { session_id = s.session_id, block_id = id, args = {} }
              blocks[#blocks + 1] = {
                block_id = id,
                size = rex.call(terminal .. ".size", call),
                process = rex.call(terminal .. ".process", call),
              }
            end
          end
        end
      end
      sessions[#sessions + 1] = { view = view, blocks = blocks }
    end
  end
end
return { sessions = sessions }
