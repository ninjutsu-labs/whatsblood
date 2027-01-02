# What the memory of a running program consists of: memory of its own by size of the pieces, how much of each is really in use, and the
# largest libraries.
#   tools\ci\memory.ps1 -Id 1234
# RUNTIME: about 3 s. It changes nothing.
param([Parameter(Mandatory)][int]$Id)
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
  public static List<string> Of(int id) {
    var outs = new List<string>();
    var p = OpenProcess(0x400, false, id);
    var whole = new Dictionary<long, long[]>();
    long at = 0; long own = 0, used = 0, files = 0, images = 0; Info i;
    while (VirtualQueryEx(p, (IntPtr)at, out i, (IntPtr)Marshal.SizeOf(typeof(Info))) != IntPtr.Zero) {
      long size = (long)i.Size;
      if (i.State == 0x1000) {
        if (i.Kind == 0x20000) {
          own += size;
          long[] w; if (!whole.TryGetValue((long)i.Whole, out w)) { w = new long[3]; whole[(long)i.Whole] = w; }
          w[0] += size; w[1] = i.First;
          long u = Used(p, (long)i.Base, size); w[2] += u; used += u;
        } else if (i.Kind == 0x40000) files += size; else images += size;
      }
      at = (long)i.Base + size;
      if (at <= 0 || at > 0x7fffffff0000) break;
    }
    CloseHandle(p);
    outs.Add(String.Format("private {0} MB in {1} pieces, {4} MB of it in use, mapped {2} MB, libraries {3} MB", own >> 20, whole.Count, files >> 20, images >> 20, used >> 20));
    var all = new List<long[]>(whole.Values);
    all.Sort((a, b) => b[0].CompareTo(a[0]));
    long rest = own;
    for (int k = 0; k < Math.Min(20, all.Count); k++) { rest -= all[k][0]; outs.Add(String.Format("  {0,8} KB, in use {2,8} KB, first made as 0x{1:x}", all[k][0] >> 10, all[k][1], all[k][2] >> 10)); }
    outs.Add(String.Format("  {0,8} KB in all others", rest >> 10));
    return outs;
  }
}
"@
[Regions]::Of($Id)
"the largest libraries:"
Get-Process -Id $Id -Module -ErrorAction SilentlyContinue | Sort-Object ModuleMemorySize -Descending | Select-Object -First 14 | ForEach-Object { "  $([math]::Round($_.ModuleMemorySize / 1MB, 1)) MB $($_.ModuleName)" }
