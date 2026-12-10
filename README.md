This is sg (Simple Git) Commands :

Core Commands
sg clone repo.link
Clones a repository.
sg init
Initializes the repo with a main branch and an initial commit ready to go. In an existing git repo it just sets sg up there, picking up where git left off (history untouched, tracking everything git already tracks).
sg end
Removes sg from the repo cleanly: git works exactly as before. History, remotes and stashes are kept; stashes sg set aside are listed with how to restore them.
sg (typing just sg with nothing after it)
Replaces git status. Shows the current branch, all branches, what’s ahead and behind, latest commits, and files/directories currently tracked by sg.
sg commit "msg"
Stages all tracked files by default, then commits them in one step.
sg diff [file or nothing to see all]
Shows differences for a specific file or all modified files.
sg nb nameitwhatyouwant
New Branch: creates a new branch and switches to it immediately.
sg sb main
Switch Branch: switches to an existing branch. Uncommitted work is set aside for the branch you leave and put back when you return (-carry brings it along instead). If the branch's code changed meanwhile and the work clashes with it, the merge panel opens right away: your files are only written once every clash is decided, and q keeps the work set aside, untouched (sg sb on the same branch tries again).
sg db nameitwhatyouwant
Delete Branch: deletes the specified branch.
sg head (also sg go, sg to)
Opens a full-screen history of all your branches as a graph, with the selected commit's details beside it. Move with the arrows, Tab jumps between branches, / searches; Enter goes to that commit (or switches to the branch if it's a branch's newest commit). sg head <commit or branch> goes there directly.
sg dp
Delete Post-head: deletes anything after the current head.
sg cc
Compress Commits: opens fzf to select commits next to each other in the current branch, then combines them into one commit with a new name you type in.
Merging & Conflict Handling
sg merge <from branch> to <into branch>
Merges changes from one branch into another, e.g. sg merge feature to main. Without "to <into branch>" it merges into the current branch, and sg merge to main merges the current branch into main. The merge is worked out in memory, so nothing changes until it's finished, and merging into a branch you're not on doesn't switch branches. If nothing clashes it just merges.
Flags:
-force: a normal merge, except that wherever the two branches clash, from's version wins. Everything that doesn't clash (including into's own edits) is kept.
-forcecopy: into becomes an exact copy of from, with all its history. Lists what's lost, asks twice (the second time you type the branch name) and keeps a backup.
Without any flag (Merge Panel):
If anything clashes, a full-screen panel lists the files with conflicts on the left and shows the selected conflict on the right, into's version (yours) beside from's (theirs).
← keeps yours, → takes theirs, b keeps both, e edits it in your editor, c adds a comment (saved in the merge commit's message), u makes it undecided again.
] and [ move between conflicts, ↑↓ between files. F finishes, q quits without changing anything.
Decisions are saved as you go: quitting and running the same sg merge again carries on where you stopped.
Retry Rule:
Finishing with conflicts still undecided makes a partial merge: undecided conflicts keep into's version, and the commit isn't recorded as a merge, so the next sg merge offers them again. Nothing gets permanently skipped. Only a merge with every conflict decided is recorded as a merge.
sg update uses the same panel when pulled commits conflict with yours.
Remote, Tracking, & History
sg connect repo.link
Connects the repo to GitHub (or any remote), checking the link works before saving it. Run it again with a new link to change it; with no link it shows where the repo is connected.
sg push
Pressing Tab opens fzf to select which branch you want to push.
sg push -force
After rewriting pushed history (sg dp, sg cc, sg merge -forcecopy), replaces the old commits on the remote. It lists what leaves the remote and asks first, and it only ever removes commits your branch once had: if someone else pushed in the meantime it refuses and shows how to bring their commits in first. Until then, sg update won't pull the old commits back in.
sg update
Pressing Tab opens fzf to choose a branch, or type all (or '*' in quotes) for all, to pull in all commits from GitHub and manage any conflicts. With no branch it updates the current one.
sg track / sg untrack
Tells sg which directory to care about (by default sg doesn't care about nor track anything; sg track . makes it care about the whole project).
Under the hood, this uses standard .gitignore.
sg blame file
Opens a full-screen view of every change to that file (following renames), who made it and when, with what each change did to the file beside it, and a summary of who touched it. L switches to who wrote each line; Enter on a line opens the change that wrote it. When piped, it prints the list of changes as text.
Built-in Rules & Architecture
Committing after sg head:
You shouldn't commit directly after moving the head (better to make a new branch). If you do commit, sg prompts you to name the new branch; by default, it names it after the commit you branched from.
Storage:
All internal state sits in .sg/ inside .git/ (.git/.sg/), keeping the project clean and 100% standard Git.
Scope boundary:
No other commands exist. For any rare advanced task, use standard git.

