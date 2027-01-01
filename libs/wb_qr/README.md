# wb_qr

QR codes from any text, in plain Blood. It needs nothing else.

```blood
let code = wb_qr.Code.encode("https://example.org")?
for y in 0..code.size {
    for x in 0..code.size { if code.is_dark(x, y) { … } }
}
```

Leave a border four squares wide around the code, and draw dark squares on a light ground: many phones read nothing else.

It picks the smallest size that fits, up to 2331 bytes, with error correction level M. The tests compare all forty sizes square by
square with [gozxing](https://github.com/makiuchi-d/gozxing).

## Licence

[MIT](LICENSE)
