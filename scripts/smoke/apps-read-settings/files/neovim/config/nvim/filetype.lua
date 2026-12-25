-- An invented file.
io.stderr:write("invented filetype ran\n")
vim.filetype.add({ extension = { invented = "inventedtype" } })
