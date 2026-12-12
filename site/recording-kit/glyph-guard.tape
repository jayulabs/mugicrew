# The glyph guard's tape (glyph-guard.mjs): prints the kit's glyph list in a grid through the real
# recording stack and screenshots it. Not a scene: it lives outside tapes/, so no loop records it.
Output "/tmp/glyph-guard.mp4"
Source "/kit/settings.tape"
Hide
Type "export PS1='' && clear" Enter
Show
Type "node /kit/glyph-guard.mjs grid /kit/glyphs.txt" Enter
Sleep 1500ms
Screenshot "/tmp/glyph-guard.png"
