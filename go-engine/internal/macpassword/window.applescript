on run argv
	set theText to item 1 of argv
	if item 3 of argv is not "" then set theText to item 3 of argv & return & return & theText
	tell current application to activate
	set theReply to display dialog theText default answer "" with hidden answer buttons {item 2 of argv, "Continue"} default button 2 cancel button 1 with title "Endstate" giving up after ((item 4 of argv) as integer)
	if gave up of theReply then error number -128
	return text returned of theReply
end run
