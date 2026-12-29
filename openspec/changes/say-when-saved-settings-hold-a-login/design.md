# Design

## Where it looks

The writer of the archive already opens and reads each file, side by side, after the redaction of a share and after an update has put the earlier files in. A look at these bytes costs no second read, and it is about what the save really has. Only files of settings are looked at, also those of restore entries that name no app and those for Home Manager. The setup, the metadata and the pictures of the look are not.

The metadata inside the archive is written before that. So the sentence is in the answer of the command and not in the save, which also keeps a save from telling others where a login is.

## What counts as a login

A person stops reading a warning that is often wrong. So this look is stricter than the one that decides whether the address of an app may enter a save (`addresses.HoldsLogin`), where a name too many only leaves out an address.

It counts in an address with a scheme (`name://`, also with the slashes escaped as in some JSON files):

- a password behind a user name before the host, or a token of a well-known service that stands there alone;
- a value behind `?`, `#` or `;` under a name that means a password, a token, an API key, an access key, a client secret or a signature.

A password before the host counts from one character. In a query, where `password=1` can be an option, it has four or more. Every other value has eight or more, with a letter and a digit.

It does not count:

- a value that is a placeholder as a whole: `${NAME}`, `$NAME`, `%NAME%`, `<name>`, `{{ name }}`, `{name}`, only stars or x, the `[user[:password]@]` of a manual, or exactly one word of a short list such as `password`, `secret`, `changeme` or `token`. A sign of a placeholder inside a value changes nothing, because a strong password has such signs. A weak password such as `password1`, or one that equals the user name, counts;
- an address at a host that is kept for examples, such as `example.com`;
- the key of a badge (`/badge.svg?token=`), which a page shows to everyone.

A comment counts. A login in a comment is in the save like any other, and a person who turned off a proxy often leaves its address there. To skip comments, the look would have to know the format of each file: `#` starts a comment in one file, a key in another and the first line of a play list in a third. A wrong guess hides a login, and a right one saves only the few samples that a program writes with real-looking values.

A person can type a password with every sign, and then no reader knows where it ends. The look takes the signs that a format writes in another way as this format does, and goes on behind a sign that usually ends an address when an `@` and a host follow. It stops at a space, at the next `://` and at the quote that stands around the address, and in XML at `<`, `>` and `"`. To go on there would find more passwords, and many texts that are none. So it finds most of such addresses, and the texts say that it does not find all. A share does not depend on it: there an address goes when an at-sign, or a name that says password, token, key or signature, stands behind its `://`. A login in the path stays in a share too, and no sentence names it. So the page says, where it speaks about sharing, that a person has to look for it.

It does not find a key that stands alone, a login in a header, a login in the path of an address, an address without a scheme, or a login in a binary file. The page says so.

A registry export is a text file in UTF-16, so the same look reaches it. Texts with variables and lists of texts stand there as bytes, so the look decodes these two (`hex(2):` and `hex(7):`). It does not look in the single registry values that the setup itself holds.

## Limits

A file over 1 MiB is not looked at and does not count for the second limit. This is the size up to which the engine already looks for the places of another system. Of one save the first 64 MiB are looked at, in the order of the archive. A limit in bytes gives the same answer on a slow and on a fast computer, and it bounds the time, because the look passes over each byte a fixed number of times.

A share cannot read a file in an old encoding, which is neither UTF-8 nor UTF-16 with a byte-order mark. Such a file stays as it is, and `unscanned` in the metadata names it. The look passes over its bytes all the same, so the sentence for others comes when it finds a login there.

## Which app, and which place

A file in the save belongs to the app of the restore entry that brings it back. A file of a config set belongs to the module of the set.

The sentence has only names that the module itself has: the longest `target` of its restore entries that holds the file, or the `dest` of a config set. A person or a program chose the names below a saved folder, and an update can keep such a file as an entry of its own. Such a name can be that of a server, of a person or of another login in the same file, and to compare it with the login that was found first is not enough. So the sentence gives the number of files instead.

An update can keep files of an app that has no row in the answer. A file can also belong to no app: one that a person wrote into the setup, or one for Home Manager. These get the sentence in `data.warnings[]`, where a client shows what stands at no app, with the code `earlier_settings_unchecked`. This code already says of the same files that nobody checked them.

## Alternatives

- **The name of the file, when it does not have a part of the login.** It would help a person more to find the file. But the look knows only the logins that it finds.
- **A new code in `data.warnings[]`.** These codes tell a client that a save lacks something or that a decision is open. A client that does not know a code must treat the save as incomplete. Nothing is missing here.
- **A look while a file is staged.** It would see the files before the redaction of a share, and not the files that an update keeps.
