# Mesure l'empreinte d'Elyon en cours d'execution (cahier des charges,
# section 2 : RAM Windows 8 a 20 Mo, CPU au repos < 0,1 %).
#
# Indicateurs :
#   - Jeu de travail prive : memoire physique propre au processus (colonne
#     « Memoire » du Gestionnaire des taches). C'est la RAM reellement occupee.
#   - Memoire privee engagee : tout ce qu'Elyon a alloue (Go, piles, tampons).
#   - Octets prives : ajoute la part que Windows engage pour les DLL systeme
#     chargees (shell32, user32...) ; Elyon ne la controle pas.
#
#   powershell -File scripts\measure.ps1 [-Process elyon] [-Seconds 10]
param([string]$Process = 'elyon', [int]$Seconds = 10)
$ErrorActionPreference = 'Stop'

Add-Type @"
using System; using System.Runtime.InteropServices;
public class ElyonVM {
 [StructLayout(LayoutKind.Sequential)] public struct MBI { public IntPtr BaseAddress, AllocationBase; public uint AllocationProtect; public ushort PartitionId; public IntPtr RegionSize; public uint State, Protect, Type; }
 [DllImport("kernel32.dll")] static extern IntPtr OpenProcess(uint a, bool i, int pid);
 [DllImport("kernel32.dll")] static extern bool CloseHandle(IntPtr h);
 [DllImport("kernel32.dll")] static extern IntPtr VirtualQueryEx(IntPtr h, IntPtr a, out MBI m, IntPtr l);
 public static long PrivateCommitted(int pid) {
  long priv = 0, a = 0; MBI m; IntPtr h = OpenProcess(0x0410, false, pid);
  while (VirtualQueryEx(h, (IntPtr)a, out m, (IntPtr)Marshal.SizeOf(typeof(MBI))) != IntPtr.Zero) {
   long s = (long)m.RegionSize;
   if (m.State == 0x1000 && m.Type == 0x20000) priv += s;
   a = (long)m.BaseAddress + s; if (a <= 0) break; }
  CloseHandle(h); return priv; } }
"@

$p = Get-Process $Process
$wsPrivate = (Get-CimInstance Win32_PerfFormattedData_PerfProc_Process -Filter "IDProcess=$($p.Id)").WorkingSetPrivate
$cpu0 = $p.TotalProcessorTime.TotalMilliseconds
Start-Sleep -Seconds $Seconds
$p.Refresh()
$cpu = ($p.TotalProcessorTime.TotalMilliseconds - $cpu0) / ($Seconds * 1000 * [Environment]::ProcessorCount) * 100

'{0} (PID {1})' -f $Process, $p.Id
'  Jeu de travail prive     : {0,7:N1} Mo   (cible 8 a 20 Mo)' -f ($wsPrivate / 1MB)
'  Memoire privee engagee   : {0,7:N1} Mo' -f ([ElyonVM]::PrivateCommitted($p.Id) / 1MB)
'  Octets prives (avec DLL) : {0,7:N1} Mo' -f ($p.PrivateMemorySize64 / 1MB)
'  Threads / handles        : {0} / {1}' -f $p.Threads.Count, $p.HandleCount
'  CPU sur {0} s             : {1:N3} %   (cible < 0,1 %)' -f $Seconds, $cpu
