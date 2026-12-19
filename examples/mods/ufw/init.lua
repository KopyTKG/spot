-- ufw keeps each rule as a comment, once per IP version:
--   ### tuple ### <action> <proto> <dport> <dst> <sport> <src> <dir> [comment=<hex>]
local function any(address)
  return (address == "0.0.0.0/0" or address == "::/0") and "any" or address
end

local function unhex(hex)
  local text = hex:gsub("%x%x", function(x) return string.char(tonumber(x, 16)) end)
  return (text:gsub("%c", " "))
end

return function(input, options)
  local rows, seen, is_rules = {}, {}, false
  for line in input:gmatch("[^\n]+") do
    if line == "*filter" then is_rules = true end
    local rule = line:match("^### tuple ### (.+)$")
    if rule then
      local f = {}
      for word in rule:gmatch("%S+") do f[#f + 1] = word end
      if #f < 7 then error("a rule is cut short: " .. line) end
      local r = { action = f[1], proto = f[2], port = f[3], to = any(f[4]), sport = f[5], from = any(f[6]), dir = f[7] }
      r.note = unhex((f[8] or ""):match("^comment=(%x*)$") or "")
      r.key = table.concat({ r.action, r.dir, r.proto, r.from, r.to, r.port }, " ")
      r.label = r.key
      local id = r.key .. " " .. r.sport
      if not seen[id] then -- the same rule for IPv4 and IPv6 is one to you
        seen[id] = true
        rows[#rows + 1] = r
      end
    end
  end
  -- Text that is not a rules file must not look like "no rules".
  if not is_rules and input:match("%S") then error("this is not a ufw rules file") end
  return rows
end
