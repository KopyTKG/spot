-- firewall.on       true or false
-- firewall.policy   what happens to traffic no rule is about
-- firewall.rules    the rules, with cells for a table
-- spot call firewall.power on|off
-- spot call firewall.allow <port> tcp|udp [<address or network>]
-- spot call firewall.delete <key of a rule>
--
-- A change runs as root once you typed your password. The call does not wait for
-- that: the values are read again when it has ended, and dialogs follow them.
local parse = spot.use("ufw")

-- A file that cannot be read is an error, never "off" or "no rules".
local function read(path)
  local text, why = spot.read(path)
  if not text then error(path .. ": " .. tostring(why)) end
  return text
end

local function rules()
  return parse(read("/etc/ufw/user.rules") .. "\n" .. read("/etc/ufw/user6.rules"))
end

spot.value("on", { every = 5000 }, function()
  return ("\n" .. read("/etc/ufw/ufw.conf")):find("\nENABLED=yes", 1, true) ~= nil
end)

spot.value("policy", { every = 5000 }, function()
  local text, names = "\n" .. read("/etc/default/ufw"), { ACCEPT = "allowed", DROP = "dropped", REJECT = "refused" }
  local function of(chain) return names[text:match("\nDEFAULT_" .. chain .. '_POLICY="?(%u+)')] or "unknown" end
  return ("in %s, out %s"):format(of("INPUT"), of("OUTPUT"))
end)

-- Why this mod cannot delete a rule, or nil. ufw's own command line can.
local function not_ours(r)
  if r.action:find("^route:") then return "it is a forwarding rule" end
  if r.dir ~= "in" and r.dir ~= "out" then return "it is for one network interface" end
  if r.sport ~= "any" then return "it has a source port" end
  if r.port == "any" then return "it has no port" end
  if r.to ~= "any" then return "it is for one address of this machine" end
end

spot.value("rules", { every = 5000 }, function()
  local rows = {}
  for _, r in ipairs(rules()) do
    rows[#rows + 1] = { key = r.key, label = r.key, cells = { r.action, r.dir, r.port, r.proto, r.from, r.note } }
  end
  return rows
end)

local running = {} -- id of a root command -> what it does, in words

local function as_root(values, words)
  running[spot.act("root.run", values)] = words
  return "asked"
end

spot.on("root_ended", function(args) -- id, name, status, ok, how
  local id = tonumber(args[1])
  local words = running[id] or args[2]
  running[id] = nil
  spot.act("notify.send", { title = args[4] == "true" and "Firewall" or "Firewall: not done", body = words })
  for _, value in ipairs({ "on", "policy", "rules" }) do spot.refresh(value) end
end)

spot.on("power", function(args)
  if args[1] ~= "on" and args[1] ~= "off" then error("power: on or off", 0) end
  return as_root({ name = args[1] == "on" and "enable" or "disable" }, "turned " .. args[1])
end)

spot.on("allow", function(args)
  local port, proto, from = args[1], args[2], args[3]
  if from == "" then from = nil end
  return as_root({ name = from and "allow-from" or "allow", port = port, proto = proto, from = from },
    ("allow %s/%s from %s"):format(tostring(port), tostring(proto), from or "anywhere"))
end)

spot.on("delete", function(args)
  for _, r in ipairs(rules()) do
    if r.key == args[1] then
      local why = not_ours(r)
      if why then error("delete this rule with ufw itself: " .. why, 0) end
      local from = r.from ~= "any" and r.from or nil
      return as_root({ name = from and "delete-from" or "delete", action = r.action, dir = r.dir, proto = r.proto, from = from, port = r.port },
        "deleted " .. r.key)
    end
  end
  error("there is no such rule (any more)", 0)
end)
