local file = io.open("@HOME@/init-ran.txt", "w")
if file then
  file:write("invented init ran\n")
  file:close()
end
