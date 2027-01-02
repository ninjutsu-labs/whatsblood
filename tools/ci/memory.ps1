# What the memory of a running program consists of: memory of its own by size of the pieces, how much of each is really in use, and the
# largest libraries.
#   tools\ci\memory.ps1 -Id 1234 [-Inside]
# With -Inside also what the large pieces look like, as shares only, never what is in them: a picture has few different values, text has letters.
# RUNTIME: about 3 s, with -Inside 10. It changes nothing.
param([Parameter(Mandatory)][int]$Id, [switch]$Inside)
Add-Type -TypeDefinition @"
using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
public static class Regions {
  [StructLayout(LayoutKind.Sequential)] struct Info { public IntPtr Base; public IntPtr Whole; public uint First; public ushort Part; public ushort Pad; public IntPtr Size; public uint State; public uint Protect; public uint Kind; public uint Pad2; }
  [DllImport("kernel32.dll")] static extern IntPtr OpenProcess(uint how, bool inherit, int id);
  [DllImport("kernel32.dll")] static extern IntPtr VirtualQueryEx(IntPtr p, IntPtr at, out Info i, IntPtr len);
  [DllImport("kernel32.dll")] static extern bool CloseHandle(IntPtr p);
  [StructLayout(LayoutKind.Sequential)] struct Page { public IntPtr At; public UIntPtr Is; }
  [DllImport("psapi.dll")] static extern bool QueryWorkingSetEx(IntPtr p, [In, Out] Page[] pages, int bytes);
  // How many bytes from here on lie in the memory of the computer now. The others are only set aside.
  static long Used(IntPtr p, long at, long size) {
    var pages = new Page[size >> 12];
    for (int k = 0; k < pages.Length; k++) pages[k].At = (IntPtr)(at + ((long)k << 12));
    if (pages.Length == 0 || !QueryWorkingSetEx(p, pages, pages.Length * Marshal.SizeOf(typeof(Page)))) return 0;
    long n = 0;
    foreach (var x in pages) if ((x.Is.ToUInt64() & 1) == 1) n++;
    return n << 12;
  }
  [DllImport("kernel32.dll")] static extern bool ReadProcessMemory(IntPtr p, IntPtr at, byte[] into, IntPtr len, out IntPtr got);
  // Only what is in use is read, as reading the rest would make it used.
  static string Look(IntPtr p, List<long[]> parts) {
    var often = new Dictionary<uint, int>(); long words = 0, letters = 0; var page = new byte[4096]; var one = new Page[1];
    foreach (var part in parts) for (long at = part[0]; at < part[0] + part[1]; at += 4096) {
      one[0].At = (IntPtr)at; one[0].Is = UIntPtr.Zero;
      if (!QueryWorkingSetEx(p, one, Marshal.SizeOf(typeof(Page))) || (one[0].Is.ToUInt64() & 1) == 0) continue;
      IntPtr got; if (!ReadProcessMemory(p, (IntPtr)at, page, (IntPtr)4096, out got)) continue;
      for (int k = 0; k < 4096; k += 4) { uint v = BitConverter.ToUInt32(page, k); int n; often.TryGetValue(v, out n); often[v] = n + 1; words++; }
      foreach (byte b in page) if (b >= 32 && b < 127) letters++;
    }
    if (words == 0) return "nothing in use";
    var all = new List<KeyValuePair<uint, int>>(often); all.Sort((a, b) => b.Value.CompareTo(a.Value));
    var s = String.Format("{0} different values, letters {1}%, the most frequent ones", often.Count, letters * 25 / words);
    for (int k = 0; k < Math.Min(4, all.Count); k++) s += String.Format(" {0}%", all[k].Value * 100L / words);
    return s;
  }
  public static List<string> Of(int id, bool inside) {
    var outs = new List<string>();
    var p = OpenProcess(inside ? 0x410u : 0x400u, false, id);
    var whole = new Dictionary<long, long[]>(); var parts = new Dictionary<long, List<long[]>>();
    long at = 0; long own = 0, used = 0, files = 0, images = 0; Info i;
    while (VirtualQueryEx(p, (IntPtr)at, out i, (IntPtr)Marshal.SizeOf(typeof(Info))) != IntPtr.Zero) {
      long size = (long)i.Size;
      if (i.State == 0x1000) {
        if (i.Kind == 0x20000) {
          own += size;
          long[] w; if (!whole.TryGetValue((long)i.Whole, out w)) { w = new long[3]; whole[(long)i.Whole] = w; parts[(long)i.Whole] = new List<long[]>(); }
          parts[(long)i.Whole].Add(new long[] { (long)i.Base, size });
          w[0] += size; w[1] = i.First;
          long u = Used(p, (long)i.Base, size); w[2] += u; used += u;
        } else if (i.Kind == 0x40000) files += size; else images += size;
      }
      at = (long)i.Base + size;
      if (at <= 0 || at > 0x7fffffff0000) break;
    }
    outs.Add(String.Format("private {0} MB in {1} pieces, {4} MB of it in use, mapped {2} MB, libraries {3} MB", own >> 20, whole.Count, files >> 20, images >> 20, used >> 20));
    var all = new List<long[]>(whole.Values);
    var looks = new Dictionary<long[], string>();
    if (inside) foreach (var e in whole) if (e.Value[0] >= 4000 << 10) looks[e.Value] = Look(p, parts[e.Key]);
    CloseHandle(p);
    all.Sort((a, b) => b[0].CompareTo(a[0]));
    long rest = own;
    for (int k = 0; k < Math.Min(20, all.Count); k++) { rest -= all[k][0]; outs.Add(String.Format("  {0,8} KB, in use {2,8} KB, first made as 0x{1:x} {3}", all[k][0] >> 10, all[k][1], all[k][2] >> 10, looks.ContainsKey(all[k]) ? looks[all[k]] : "")); }
    outs.Add(String.Format("  {0,8} KB in all others", rest >> 10));
    return outs;
  }
}
"@
[Regions]::Of($Id, $Inside)
"the largest libraries:"
Get-Process -Id $Id -Module -ErrorAction SilentlyContinue | Sort-Object ModuleMemorySize -Descending | Select-Object -First 14 | ForEach-Object { "  $([math]::Round($_.ModuleMemorySize / 1MB, 1)) MB $($_.ModuleName)" }
