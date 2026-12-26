-- guard.lua — a Lua filter on the gateway's "admin" route. It does the three
-- things a data-plane Lua filter typically does: observe, mutate, and gate.

-- observe: log the request through the go-spring log pipeline.
log("incoming " .. req.method .. " " .. req.path)

-- mutate: tag every response so clients can see the filter ran.
resp.set_header("X-Lua-Filter", "guard")

-- gate: deny unless the request carries the expected token. deny() writes the
-- response and short-circuits, so the route is never proxied. Always return
-- right after deny().
if req.header("X-Token") ~= "sesame" then
    deny(403, "forbidden: bad token")
    return
end
