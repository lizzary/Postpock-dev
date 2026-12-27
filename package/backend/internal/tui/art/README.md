# Pictures of the terminal

Pixel art for the terminal, embedded into the program. Each file is a grid of pixels, one character each, read
top to bottom. A pixel is half a cell wide and half a cell tall, so two rows of the file make one row of the
terminal and the picture looks twice as tall as the text in an editor.

| Character | Colour |
| --- | --- |
| `.` | nothing: the sky shows through |
| `M` `m` | the moon, lit and in shade |
| `D` `d` | the pocket's denim, lit and in shade |
| `h` | the inside of the pocket, seen over its hem |
| `c` | stitching |

The moon and the pocket are separate pictures because the moon moves: it rises out of the pocket while PostPock
starts and sinks back into it while PostPock stops. The moon is drawn in front of the pocket's inside (`h`) and
behind everything else of the pocket, and nothing of it shows below the row of `h`, the pocket's hem. Both files
of a size have the same width and height; the tests check that, and that every character has a colour.
