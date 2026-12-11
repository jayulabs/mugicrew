<!-- Draft prose for tutorial section 0, from the grilling "Final prose of the tutorial from Before you start through landing the Chart". The Spec's Build moves it into site/learn, points its /learn/tutorial/* links at the sections' real paths, and fills the bracketed placeholders. -->

# 0. Set up to follow along

Reading only? Skip to [section 1](/learn/tutorial/meet-the-tui). This section sets up an empty repo for the to-do app and checks that mugicrew is ready to work in it.

## What you need

- **mugicrew installed**, by the [install guide](/try/install), with `mugicrew doctor` passing on your machine. The guide covers Claude Code, bd and Dolt, which mugicrew needs.
- **A Go toolchain**, version [Go version the kit's run used] or later. `go version` tells you yours.

Following along means a full run with real agents. Every session you start, and every piece of work the crew does on its own, uses your Claude plan. Our run of the whole tutorial took [measured time] and used about [measured share] of a [plan name] plan's [usage window]. Most of that time you're waiting, not typing, so you can step away between sections.

## Make the empty repo

The crew builds the to-do app in a repo of its own. Make one, and give it a first commit, because mugicrew cuts its branches from that commit:

```bash
mkdir todo && cd todo
git init -b main
go mod init example.com/todo
git add go.mod
git commit -m "Start the to-do app"
```

This repo is your **Workspace**: the repo whose code mugicrew changes. Its `main` branch is the **mainline**. Every change the crew makes reaches mainline as one commit, and only once you've approved it. You won't commit on `main` yourself again until section 9, and when you do it'll be on purpose.

## Set mugicrew up in it

```bash
mugicrew init
```

`init` makes the store where mugicrew keeps its record of the work. It asks two questions:

- **An issue prefix:** a short name that every id in this Workspace starts with. Type `todo`.
- **Mouse mode:** answer `n` unless you want to click in the TUI.

It ends by suggesting `mugicrew init workspace`. You can skip it: that command writes settings a team shares, and with none written mugicrew runs on its defaults, which is all this tutorial needs.

Then ask mugicrew whether everything is ready:

```bash
mugicrew doctor
```

Each check prints a line starting `ok`, `warn` or `FAIL`. You're ready when the last line reads `all N checks ok`. If it doesn't, run `mugicrew doctor fix` and work through anything it lists under *Left for you (manual)*, then run `mugicrew doctor` again.

[snapshot: mugicrew doctor ending in all N checks ok]

You haven't started anything yet. The crew does nothing until you file some work and start the loop, which happens in section 4.

## Or have your agent do it

If you'd rather not type these yourself, you can ask a coding agent such as Claude Code to do the setup. Open it in the folder where you keep your projects and paste:

> Make a new folder named `todo` and set it up as a Go project: `git init -b main`, `go mod init example.com/todo`, then commit `go.mod` with the message "Start the to-do app". In that folder, run `mugicrew init --prefix todo --mouse off`, then `mugicrew doctor`. If doctor reports a problem, run `mugicrew doctor fix` and tell me about anything it leaves for me to do by hand. Don't run `mugicrew init workspace`, and don't create any other files.

:::caution
An agent runs these commands on your machine. Read each command before you let it run, and stop it if it does anything this section doesn't list. The commands above are the reference: if the result differs, compare it with them. When it's done, run `mugicrew doctor` yourself to check.
:::

## Next

[Meet the TUI and file the Signal](/learn/tutorial/meet-the-tui): open mugicrew and ask the crew for the to-do app.
