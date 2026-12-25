-- An invented file.
io.stderr:write("invented init ran\n")
require("invented")
vim.o.exrc = false
vim.cmd.colorscheme("invented")
vim.lsp.enable("invented")
