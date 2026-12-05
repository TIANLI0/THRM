using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.IO.Pipes;
using System.Linq;
using System.Reflection;
using System.Runtime.InteropServices;
using System.ServiceProcess;
using System.Text;
using System.Threading;
using LibreHardwareMonitor.Hardware;
using LibreHardwareMonitor.Hardware.Gpu;
using LibreHardwareMonitor.PawnIo;
using Newtonsoft.Json;

namespace THRM.TempBridge
{
    public class TemperatureData
    {
        public int CpuTemp { get; set; }
        public int GpuTemp { get; set; }
        public double CpuPower { get; set; }
        public double GpuPower { get; set; }
        public int MaxTemp { get; set; }
        public int ControlTemp { get; set; }
        public string ControlSource { get; set; }
        public string SelectedGpuDevice { get; set; }
        public string CpuModel { get; set; }
        public string GpuModel { get; set; }
        public TemperatureSensor[] CpuSensors { get; set; }
        public TemperatureSensor[] GpuSensors { get; set; }
        public PowerSensor[] CpuPowerSensors { get; set; }
        public PowerSensor[] GpuPowerSensors { get; set; }
        public TemperatureGpuDevice[] GpuDevices { get; set; }
        // OtherSensors 是 CPU/GPU 之外一切能读到的温度：内存、硬盘、主板、EC、
        // 电源等。归属由 Key 前缀标明（memory/ storage/ board/ ...），与 cpu/ gpu/
        // 是同一套约定，因此上层不需要再引入新的分类字段。
        public TemperatureSensor[] OtherSensors { get; set; }
        public long UpdateTime { get; set; }
        public bool Success { get; set; }
        public string Error { get; set; }
        // CPU 温度单独的故障说明。GPU 可读而 CPU 读不到时 Success 仍为 true
        // （GPU 基准的控温依然成立），但界面必须能告诉用户 CPU 为什么是空的、
        // 以及怎么修——否则只会看到一个没有任何解释的"无数据"。
        public string CpuTempError { get; set; }
        // 精简结果（见 TemperatureSelection.Compact）：CpuSensors 只含选中的传感器，
        // GPU/功耗传感器清单与 GpuDevices 为 null。
        public bool Compact { get; set; }

        public TemperatureData()
        {
            ControlSource = "max";
            SelectedGpuDevice = "auto";
            CpuModel = string.Empty;
            GpuModel = string.Empty;
            CpuTempError = string.Empty;
            CpuSensors = Array.Empty<TemperatureSensor>();
            GpuSensors = Array.Empty<TemperatureSensor>();
            CpuPowerSensors = Array.Empty<PowerSensor>();
            GpuPowerSensors = Array.Empty<PowerSensor>();
            GpuDevices = Array.Empty<TemperatureGpuDevice>();
            OtherSensors = Array.Empty<TemperatureSensor>();
            Error = string.Empty;
        }
    }

    public class TemperatureSensor
    {
        public string Key { get; set; }
        public string Name { get; set; }
        public int Value { get; set; }

        public TemperatureSensor()
        {
            Key = string.Empty;
            Name = string.Empty;
        }
    }

    public class PowerSensor
    {
        public string Key { get; set; }
        public string Name { get; set; }
        public double Value { get; set; }

        public PowerSensor()
        {
            Key = string.Empty;
            Name = string.Empty;
        }
    }

    public class TemperatureGpuDevice
    {
        public string Key { get; set; }
        public string Name { get; set; }
        public string Vendor { get; set; }
        public TemperatureSensor[] Sensors { get; set; }
        public PowerSensor[] PowerSensors { get; set; }

        public TemperatureGpuDevice()
        {
            Key = "auto";
            Name = string.Empty;
            Vendor = string.Empty;
            Sensors = Array.Empty<TemperatureSensor>();
            PowerSensors = Array.Empty<PowerSensor>();
        }
    }

    public class TemperatureSelection
    {
        public string TempSource { get; set; }
        public string GpuDevice { get; set; }
        public string CpuSensor { get; set; }
        public string GpuSensor { get; set; }
        // 停用 GPU 监测：混合显卡笔记本上轮询 GPU 传感器会持续唤醒独显。
        public bool DisableGpu { get; set; }
        // 扩展传感器：内存、硬盘、主板/EC 等 CPU 与 GPU 之外的温度源。
        // 独立开关是因为它们要额外打开 SMART / SPD / Super I/O 通道，
        // 对常驻后台的核心来说不是零成本，且个别机型上会与其他监控软件抢占 EC。
        public bool ExtendedSensors { get; set; }
        // 多选的 CPU 传感器（由上层取平均）。精简结果里只回传这些传感器。
        public string[] CpuSensors { get; set; }
        // 精简结果：只回传标量读数与 CpuSensors 选中的传感器，不序列化完整清单；
        // 手动指定 GPU 时只刷新那一块 GPU。上层没有界面在看时使用。
        // 旧版上层不发送该字段，默认 false，行为与以前完全一致。
        public bool Compact { get; set; }

        public TemperatureSelection()
        {
            TempSource = "max";
            GpuDevice = "auto";
            CpuSensor = "auto";
            GpuSensor = "auto";
            DisableGpu = false;
            ExtendedSensors = false;
            CpuSensors = Array.Empty<string>();
            Compact = false;
        }
    }

    public class GpuCandidate
    {
        public string Key { get; set; }
        public string Model { get; set; }
        public string Vendor { get; set; }
        public HardwareType HardwareType { get; set; }
        public System.Collections.Generic.List<TemperatureSensor> Sensors { get; set; }
        public System.Collections.Generic.List<PowerSensor> PowerSensors { get; set; }

        public GpuCandidate()
        {
            Key = "auto";
            Model = string.Empty;
            Vendor = string.Empty;
            Sensors = new System.Collections.Generic.List<TemperatureSensor>();
            PowerSensors = new System.Collections.Generic.List<PowerSensor>();
        }
    }

    internal sealed class GpuPowerStateGate
    {
        private const uint CR_SUCCESS = 0;
        private const uint DIGCF_PRESENT = 0x00000002;
        private const int ERROR_NO_MORE_ITEMS = 259;
        private const uint DEVPROP_TYPE_BINARY = 0x00001003;
        private const int PowerDeviceD3 = 4;
        private readonly HashSet<string> _sleepingDevices = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
        private bool _allNvidiaAsleep;

        private static readonly Guid GuidDevClassDisplay =
            new Guid("4D36E968-E325-11CE-BFC1-08002BE10318");
        private static readonly Guid DevpropkeyDevicePowerDataFmtid =
            new Guid("A45C254E-DF1C-4EFD-8020-67D146A850E0");
        private const uint DevpropkeyDevicePowerDataPid = 32;

        [StructLayout(LayoutKind.Sequential)]
        private struct SP_DEVINFO_DATA
        {
            public uint cbSize;
            public Guid ClassGuid;
            public uint DevInst;
            public IntPtr Reserved;
        }

        [StructLayout(LayoutKind.Sequential)]
        private struct DEVPROPKEY
        {
            public Guid fmtid;
            public uint pid;
        }

        [DllImport("setupapi.dll", CharSet = CharSet.Unicode, ExactSpelling = true, SetLastError = true)]
        private static extern IntPtr SetupDiGetClassDevsW(
            ref Guid classGuid, IntPtr enumerator, IntPtr hwndParent, uint flags);

        [DllImport("setupapi.dll", ExactSpelling = true, SetLastError = true)]
        private static extern bool SetupDiEnumDeviceInfo(
            IntPtr deviceInfoSet, uint memberIndex, ref SP_DEVINFO_DATA deviceInfoData);

        [DllImport("setupapi.dll", CharSet = CharSet.Unicode, ExactSpelling = true, SetLastError = true)]
        private static extern bool SetupDiGetDeviceInstanceIdW(
            IntPtr deviceInfoSet, ref SP_DEVINFO_DATA deviceInfoData,
            StringBuilder deviceInstanceId, uint deviceInstanceIdSize, out uint requiredSize);

        [DllImport("setupapi.dll", SetLastError = true)]
        private static extern bool SetupDiDestroyDeviceInfoList(IntPtr deviceInfoSet);

        [DllImport("cfgmgr32.dll", ExactSpelling = true)]
        private static extern uint CM_Get_DevNode_PropertyW(
            uint devInst, ref DEVPROPKEY propertyKey, out uint propertyType,
            IntPtr propertyBuffer, ref uint propertyBufferSize, uint ulFlags);

        public static GpuPowerStateGate Capture(IComputer computer)
        {
            var powerState = new GpuPowerStateGate();
            if (computer.Hardware.Any(hardware => hardware.HardwareType == HardwareType.GpuNvidia))
            {
                powerState.ReadSleepingDevices();
            }
            return powerState;
        }

        public bool ShouldSkip(IHardware hardware)
        {
            if (hardware.HardwareType != HardwareType.GpuNvidia)
            {
                return false;
            }

            string deviceId = (hardware as GenericGpu)?.DeviceId;
            return string.IsNullOrEmpty(deviceId) ? _allNvidiaAsleep : _sleepingDevices.Contains(deviceId);
        }

        private void ReadSleepingDevices()
        {
            Guid classGuid = GuidDevClassDisplay;
            IntPtr infoSet = SetupDiGetClassDevsW(
                ref classGuid, IntPtr.Zero, IntPtr.Zero, DIGCF_PRESENT);
            if (infoSet == IntPtr.Zero || infoSet == new IntPtr(-1))
            {
                return;
            }

            try
            {
                bool allNvidiaAsleep = true;
                var instanceId = new StringBuilder(256);
                var devInfo = new SP_DEVINFO_DATA
                {
                    cbSize = (uint)Marshal.SizeOf(typeof(SP_DEVINFO_DATA))
                };

                for (uint index = 0; SetupDiEnumDeviceInfo(infoSet, index, ref devInfo); index++)
                {
                    instanceId.Clear();
                    if (!SetupDiGetDeviceInstanceIdW(infoSet, ref devInfo, instanceId,
                            (uint)instanceId.Capacity, out _))
                    {
                        allNvidiaAsleep = false;
                        continue;
                    }
                    string deviceId = instanceId.ToString();
                    if (!deviceId.StartsWith(@"PCI\VEN_10DE&", StringComparison.OrdinalIgnoreCase))
                    {
                        continue;
                    }

                    if (ReadDevicePowerState(devInfo.DevInst) == PowerDeviceD3)
                    {
                        _sleepingDevices.Add(deviceId);
                    }
                    else
                    {
                        allNvidiaAsleep = false;
                    }
                }

                _allNvidiaAsleep = Marshal.GetLastWin32Error() == ERROR_NO_MORE_ITEMS &&
                                   allNvidiaAsleep && _sleepingDevices.Count > 0;
            }
            finally
            {
                SetupDiDestroyDeviceInfoList(infoSet);
            }
        }

        private static int ReadDevicePowerState(uint devInst)
        {
            var key = new DEVPROPKEY
            {
                fmtid = DevpropkeyDevicePowerDataFmtid,
                pid = DevpropkeyDevicePowerDataPid
            };
            uint propertyType;
            uint bufferSize = 256;
            IntPtr buffer = Marshal.AllocHGlobal((int)bufferSize);
            try
            {
                uint cr = CM_Get_DevNode_PropertyW(devInst, ref key, out propertyType,
                    buffer, ref bufferSize, 0);
                if (cr != CR_SUCCESS || propertyType != DEVPROP_TYPE_BINARY || bufferSize < 8)
                {
                    return -1;
                }

                return Marshal.ReadInt32(buffer, 4);
            }
            finally
            {
                Marshal.FreeHGlobal(buffer);
            }
        }
    }

    public class UpdateVisitor : IVisitor
    {
        private readonly Func<IHardware, bool> _shouldSkip;

        public UpdateVisitor(Func<IHardware, bool> shouldSkip)
        {
            _shouldSkip = shouldSkip;
        }

        public void VisitComputer(IComputer computer)
        {
            computer.Traverse(this);
        }

        public void VisitHardware(IHardware hardware)
        {
            if (_shouldSkip != null && _shouldSkip(hardware))
            {
                return;
            }

            hardware.Update();
            foreach (IHardware subHardware in hardware.SubHardware)
                subHardware.Accept(this);
        }

        public void VisitSensor(ISensor sensor) { }
        public void VisitParameter(IParameter parameter) { }
    }

    public class Command
    {
        public string Type { get; set; }
        public string Data { get; set; }
    }

    public class Response
    {
        public bool Success { get; set; }
        public string Error { get; set; }
        public TemperatureData Data { get; set; }
    }

    class Program
    {
        private const string PipeName = "THRM_TempBridge";
        private const string MutexName = @"Global\THRM_TempBridge_Singleton";
        private const int MaxInitRetries = 3;
        private const int InitRetryDelayMs = 2000;
        private const int ConsecutiveFailuresBeforeReinit = 5;
        private const int MemoryTrimIntervalSeconds = 60;

        // CPU 温度依赖 PawnIO 驱动读取 MSR，没有可用的替代来源（Windows ACPI 温区不是
        // CPU 核心温度，见 GetTemperatureDataUnsafe 中的说明）。因此读不到时唯一有意义的
        // 指引就是修复 PawnIO 本身——THRM 自带安装包，可在应用内一键重装，不需要用户
        // 自己去下载。
        private const string PawnIoRemediationHint =
            "CPU 温度依赖 PawnIO 驱动读取，请在 THRM 内点击“重装 PawnIO”（应用已自带安装包），完成后重启 THRM；" +
            "若仍不可用，请关闭可能独占硬件传感器的其它监控软件（如 HWiNFO、AIDA64、Armoury Crate、LenovoLegionToolkit）后重试";
        private static Computer computer;
        // 是否启用 GPU 硬件监控。停用时 LibreHardwareMonitor 完全不初始化 GPU
        // 子系统（NVAPI/NVML 等），避免混合显卡笔记本的独显被轮询唤醒。
        private static bool gpuMonitoringEnabled = true;
        // 为避开会崩溃的 GPU 驱动接口而强制停用时，不允许监测设置再把 GPU 打开。
        private static bool gpuMonitoringForcedOff = false;
        private static bool extendedSensorsEnabled = false;
        private static bool running = true;
        private static readonly object lockObject = new object();
        private static Mutex singleInstanceMutex;
        private static int consecutiveFailures = 0;
        private static string lastHardwareMonitorError = string.Empty;
        private static DateTime lastMemoryTrimUtc = DateTime.MinValue;
        private static readonly IntPtr TrimWorkingSetSentinel = new IntPtr(-1);

        [DllImport("kernel32.dll")]
        private static extern bool SetProcessWorkingSetSize(IntPtr process, IntPtr minimumWorkingSetSize, IntPtr maximumWorkingSetSize);

        static void Main(string[] args)
        {
            ConfigureConsoleEncoding();

            AppDomain.CurrentDomain.UnhandledException += (_, e) =>
            {
                LogUnhandledException("AppDomain", e.ExceptionObject as Exception);
            };
            System.Threading.Tasks.TaskScheduler.UnobservedTaskException += (_, e) =>
            {
                LogUnhandledException("TaskScheduler", e.Exception);
                e.SetObserved();
            };

            bool diagnosticMode = ShouldRunDiagnosticMode(args);
            bool pipeMode = ShouldRunPipeMode(args);

            // 启动参数必须在首次 InitializeHardwareMonitor 之前生效：主程序的监测设置
            // 要等第一条 GetTemperature 才送达，而 GPU 子系统的崩溃就发生在那之前。
            if (HasArg(args, "--disable-gpu"))
            {
                gpuMonitoringEnabled = false;
            }
            if (HasArg(args, "--skip-intel-gcl"))
            {
                DisableIntelGcl();
            }

            try
            {
                if (diagnosticMode)
                {
                    RunConsoleDiagnostics();
                    return;
                }

                // 初始化硬件监控
                if (!pipeMode)
                {
                    RunStdioMode();
                    return;
                }

                using (var instanceHandle = AcquirePipeInstance())
                {
                    if (instanceHandle == null)
                    {
                        Console.WriteLine($"PIPE:{PipeName}|ATTACH");
                        Console.Out.Flush();
                        return;
                    }

                    InitializeHardwareMonitor();

                    // 输出管道名称，让主程序知道如何连接
                    Console.WriteLine($"PIPE:{PipeName}|OWNER");
                    Console.Out.Flush();

                    // 启动管道服务器
                    StartPipeServer();
                }
            }
            catch (Exception ex)
            {
                if (diagnosticMode)
                {
                    Console.Error.WriteLine("THRM TempBridge 启动失败");
                    Console.Error.WriteLine($"错误: {ex.Message}");
                }
                else
                {
                    Console.WriteLine($"ERROR:{ex.Message}");
                }
                Environment.Exit(1);
            }
            finally
            {
                CloseComputerSafely("process-finally");
                if (singleInstanceMutex != null)
                {
                    singleInstanceMutex.Dispose();
                    singleInstanceMutex = null;
                }
            }
        }

        static void ConfigureConsoleEncoding()
        {
            try
            {
                var utf8NoBom = new UTF8Encoding(false);
                if (Console.IsOutputRedirected)
                {
                    Console.SetOut(new StreamWriter(Console.OpenStandardOutput(), utf8NoBom) { AutoFlush = true });
                }
                if (Console.IsErrorRedirected)
                {
                    Console.SetError(new StreamWriter(Console.OpenStandardError(), utf8NoBom) { AutoFlush = true });
                }
            }
            catch
            {
            }
        }

        static void LogUnhandledException(string source, Exception ex)
        {
            if (ex == null)
            {
                return;
            }

            try
            {
                Console.Error.WriteLine("[fatal] " + source + ": " + ex);
                Console.Error.Flush();
            }
            catch
            {
            }
        }

        static void CloseComputerSafely(string reason)
        {
            var current = computer;
            computer = null;
            if (current == null)
            {
                return;
            }

            try
            {
                current.Close();
            }
            catch (Exception ex)
            {
                lastHardwareMonitorError = "LibreHardwareMonitor close failed (" + reason + "): " + ex.Message;
                try
                {
                    Console.Error.WriteLine("[cleanup] " + lastHardwareMonitorError);
                    Console.Error.Flush();
                }
                catch
                {
                }
            }
        }

        static void RunStdioMode()
        {
            var initStopwatch = Stopwatch.StartNew();
            LogInitProgress("stdio 模式启动，开始初始化硬件监控");
            InitializeHardwareMonitor();
            LogInitProgress(string.Format("硬件监控初始化完成，耗时 {0} ms", initStopwatch.ElapsedMilliseconds));

            using (var stdin = Console.OpenStandardInput())
            using (var stdout = Console.OpenStandardOutput())
            using (var reader = new StreamReader(stdin))
            using (var writer = new StreamWriter(stdout) { AutoFlush = true })
            {
                writer.WriteLine("READY:STDIO");
                ServeCommandLoop(reader, writer);
            }
        }

        /// <summary>
        /// 通过 stderr 输出初始化进度（以 "[init]" 前缀标记），主程序会将其记录到日志，
        /// 用于诊断部分设备上桥接启动缓慢或失败的问题。
        /// </summary>
        static void LogInitProgress(string message)
        {
            try
            {
                Console.Error.WriteLine("[init] " + message);
                Console.Error.Flush();
            }
            catch
            {
            }
        }

        static IDisposable AcquirePipeInstance()
        {
            bool createdNew;
            singleInstanceMutex = new Mutex(false, MutexName, out createdNew);

            bool acquired = false;
            try
            {
                acquired = singleInstanceMutex.WaitOne(0, false);
            }
            catch (AbandonedMutexException)
            {
                acquired = true;
            }

            if (!acquired)
            {
                return null;
            }

            return new MutexHandle(singleInstanceMutex);
        }

        static bool ShouldRunDiagnosticMode(string[] args)
        {
            if (ShouldRunPipeMode(args))
            {
                return false;
            }

            if (HasArg(args, "--diag") || HasArg(args, "--diagnose"))
            {
                return true;
            }

            return Environment.UserInteractive && !Console.IsOutputRedirected;
        }

        static bool ShouldRunPipeMode(string[] args)
        {
            return HasArg(args, "--pipe");
        }

        /// <summary>
        /// 让 LibreHardwareMonitor 跳过 Intel GCL（驱动自带的 ControlLib.dll）。
        /// 部分机器上 IntelGcl.ctlEnumerateDevices 会在驱动内部触发 AccessViolation，
        /// .NET 无法捕获这类异常，桥接进程会在握手前直接崩溃，连 CPU 温度都读不到。
        /// 跳过 GCL 只损失 Intel 独显遥测，核显仍走 D3D 路径。LHM 没有公开开关，
        /// 只能通过反射把 IsAvailable 置为 false；找不到时退化为停用整个 GPU 监测。
        /// </summary>
        static void DisableIntelGcl()
        {
            try
            {
                Type gclType = typeof(Computer).Assembly.GetType("LibreHardwareMonitor.Interop.IntelGcl", false);
                PropertyInfo availableProperty = gclType?.GetProperty("IsAvailable", BindingFlags.Public | BindingFlags.Static);
                if (availableProperty != null && availableProperty.CanWrite)
                {
                    availableProperty.SetValue(null, false);
                    LogInitProgress("已按启动参数跳过 Intel GCL（ControlLib.dll）");
                    return;
                }

                LogInitProgress("未找到 IntelGcl.IsAvailable，改为停用 GPU 监测以避开 Intel GCL");
            }
            catch (Exception ex)
            {
                LogInitProgress("跳过 Intel GCL 失败，改为停用 GPU 监测: " + ex.Message);
            }

            gpuMonitoringEnabled = false;
            gpuMonitoringForcedOff = true;
        }

        static bool HasArg(string[] args, string expected)
        {
            if (args == null || args.Length == 0)
            {
                return false;
            }

            return args.Any(arg => string.Equals(arg, expected, StringComparison.OrdinalIgnoreCase));
        }

        static void RunConsoleDiagnostics()
        {
            Console.WriteLine("THRM TempBridge 诊断模式");
            Console.WriteLine($"时间: {DateTime.Now:yyyy-MM-dd HH:mm:ss}");
            Console.WriteLine();

            InitializeHardwareMonitor();

            TemperatureData data = GetTemperatureData(new TemperatureSelection());
            PrintTemperatureSummary(data);
            Console.WriteLine();
            PrintHardwareSnapshot();

            if (!data.Success)
            {
                Environment.Exit(1);
            }
        }

        static void PrintTemperatureSummary(TemperatureData data)
        {
            Console.WriteLine("温度结果");
            Console.WriteLine($"CPU: {FormatTemperature(data.CpuTemp)}");
            Console.WriteLine($"GPU: {FormatTemperature(data.GpuTemp)}");
            Console.WriteLine($"MAX: {FormatTemperature(data.MaxTemp)}");
            Console.WriteLine($"Success: {data.Success}");

            if (!string.IsNullOrEmpty(data.Error))
            {
                Console.WriteLine($"Error: {data.Error}");
            }
        }

        static string FormatTemperature(int value)
        {
            return value > 0 ? value + "°C" : "N/A";
        }

        static void PrintHardwareSnapshot()
        {
            Console.WriteLine("温度传感器快照");

            if (computer == null)
            {
                Console.WriteLine("- LibreHardwareMonitor 未初始化，无法读取 CPU 温度");
                Console.WriteLine("- " + PawnIoRemediationHint);
                if (!string.IsNullOrWhiteSpace(lastHardwareMonitorError))
                {
                    Console.WriteLine("- 初始化信息: " + lastHardwareMonitorError);
                }
                return;
            }

            bool foundAny = false;
            foreach (IHardware hardware in computer.Hardware)
            {
                foundAny |= PrintHardwareSnapshotRecursive(hardware, 0);
            }

            if (!foundAny)
            {
                Console.WriteLine("- 未发现可用的温度传感器");
            }
        }

        static bool PrintHardwareSnapshotRecursive(IHardware hardware, int indentLevel)
        {
            bool wroteLine = false;
            string indent = new string(' ', indentLevel * 2);

            foreach (ISensor sensor in hardware.Sensors)
            {
                if (sensor.SensorType != SensorType.Temperature && sensor.SensorType != SensorType.Power)
                {
                    continue;
                }

                string valueText = sensor.Value.HasValue
                    ? sensor.Value.Value.ToString("F1") + (sensor.SensorType == SensorType.Power ? " W" : "°C")
                    : "N/A";
                Console.WriteLine(
                    string.Format(
                        "{0}- [{1}] {2} / {3}: {4}",
                        indent,
                        hardware.HardwareType,
                        hardware.Name,
                        sensor.Name,
                        valueText
                    )
                );
                wroteLine = true;
            }

            foreach (IHardware subHardware in hardware.SubHardware)
            {
                if (PrintHardwareSnapshotRecursive(subHardware, indentLevel + 1))
                {
                    wroteLine = true;
                }
            }

            return wroteLine;
        }

        static void InitializeHardwareMonitor()
        {
            var pawnIoStopwatch = Stopwatch.StartNew();
            string pawnIoMessage = EnsurePawnIoReady();
            LogInitProgress(string.Format("PawnIO 检查完成，耗时 {0} ms{1}", pawnIoStopwatch.ElapsedMilliseconds,
                string.IsNullOrWhiteSpace(pawnIoMessage) ? string.Empty : "：" + pawnIoMessage));

            Exception lastException = null;
            for (int attempt = 1; attempt <= MaxInitRetries; attempt++)
            {
                var attemptStopwatch = Stopwatch.StartNew();
                try
                {
                    if (computer != null)
                    {
                        CloseComputerSafely("init-retry-reset");
                    }

                    LogInitProgress(string.Format("LibreHardwareMonitor 初始化尝试 {0}/{1}", attempt, MaxInitRetries));

                    computer = new Computer
                    {
                        IsCpuEnabled = true,
                        IsGpuEnabled = gpuMonitoringEnabled,
                        // 内存 / 硬盘 / 主板 / EC / 电源：只有开了扩展传感器才打开。
                        // 这几项要各自建立 SPD、SMART、Super I/O 通道，常驻后台时是实打实的
                        // 开销；关掉时必须在 Computer 层面关，光是不读取并不能停止轮询。
                        IsMemoryEnabled = extendedSensorsEnabled,
                        IsMotherboardEnabled = extendedSensorsEnabled,
                        IsControllerEnabled = extendedSensorsEnabled,
                        IsStorageEnabled = extendedSensorsEnabled,
                        IsPsuEnabled = extendedSensorsEnabled,
                        IsBatteryEnabled = extendedSensorsEnabled,
                        IsNetworkEnabled = false
                    };

                    computer.Open();
                    var powerState = GpuPowerStateGate.Capture(computer);
                    computer.Accept(new UpdateVisitor(powerState.ShouldSkip));

                    // Verify we can actually read at least one temperature
                    if (HasAnyTemperatureSensor(computer))
                    {
                        consecutiveFailures = 0;
                        lastHardwareMonitorError = string.Empty;
                        LogInitProgress(string.Format("发现有效温度传感器，初始化成功（第 {0} 次尝试，耗时 {1} ms）",
                            attempt, attemptStopwatch.ElapsedMilliseconds));
                        TrimWorkingSetIfIdle(true);
                        return;
                    }

                    lastException = new InvalidOperationException("LibreHardwareMonitor 未发现有效温度传感器");
                    LogInitProgress(string.Format("第 {0} 次尝试未发现有效温度传感器（耗时 {1} ms）",
                        attempt, attemptStopwatch.ElapsedMilliseconds));

                    // No sensors found - PawnIO may not be fully ready
                    if (attempt < MaxInitRetries)
                    {
                        CloseComputerSafely("init-no-sensors");
                        Thread.Sleep(InitRetryDelayMs);
                    }
                }
                catch (Exception ex)
                {
                    lastException = ex;
                    LogInitProgress(string.Format("第 {0} 次初始化尝试异常（耗时 {1} ms）: {2}",
                        attempt, attemptStopwatch.ElapsedMilliseconds, ex.Message));
                    if (attempt < MaxInitRetries)
                    {
                        CloseComputerSafely("init-exception");
                        Thread.Sleep(InitRetryDelayMs);
                    }
                }
            }

            // If we get here, all retries exhausted but computer may still be open
            // (just without working sensors). Keep it - it might recover on next update.
            lastHardwareMonitorError = BuildHardwareMonitorError(lastException, pawnIoMessage);
            LogInitProgress("硬件监控初始化未完全成功，将使用兜底温度读取：" + lastHardwareMonitorError);
            TrimWorkingSetIfIdle(true);
        }

        static string BuildHardwareMonitorError(Exception exception, string pawnIoMessage)
        {
            var parts = new System.Collections.Generic.List<string>();
            if (exception != null && !string.IsNullOrWhiteSpace(exception.Message))
            {
                parts.Add(exception.Message);
            }
            if (!string.IsNullOrWhiteSpace(pawnIoMessage))
            {
                parts.Add(pawnIoMessage);
            }
            if (parts.Count == 0)
            {
                parts.Add("LibreHardwareMonitor 暂未返回有效温度传感器");
            }
            return string.Join("；", parts.ToArray());
        }

        static bool HasAnyTemperatureSensor(Computer comp)
        {
            foreach (IHardware hardware in comp.Hardware)
            {
                if (HasTemperatureSensorRecursive(hardware))
                    return true;
            }
            return false;
        }

        static bool HasTemperatureSensorRecursive(IHardware hardware)
        {
            foreach (ISensor sensor in hardware.Sensors)
            {
                if (sensor.SensorType == SensorType.Temperature && sensor.Value.HasValue && sensor.Value.Value > 0)
                    return true;
            }
            foreach (IHardware sub in hardware.SubHardware)
            {
                if (HasTemperatureSensorRecursive(sub))
                    return true;
            }
            return false;
        }

        static string EnsurePawnIoReady()
        {
            if (!PawnIo.IsInstalled)
            {
                return "PawnIO 驱动未安装，无法读取 CPU 温度：" + PawnIoRemediationHint;
            }

            // Check PawnIO driver service is running; start it only when stopped.
            // Do not stop/restart it here because other hardware tools may share the same driver.
            try
            {
                using (var sc = new ServiceController("PawnIO"))
                {
                    if (sc.Status != ServiceControllerStatus.Running)
                    {
                        sc.Start();
                        sc.WaitForStatus(ServiceControllerStatus.Running, TimeSpan.FromSeconds(3));
                    }
                }
            }
            catch (InvalidOperationException)
            {
                // Service not found - PawnIO may use a different service name, continue
            }
            catch (System.ServiceProcess.TimeoutException)
            {
                return "PawnIO 服务启动超时，可能正被系统或其它硬件监控工具占用；已继续使用兼容温度读取";
            }
            catch (Exception ex)
            {
                return "PawnIO 服务检查失败: " + ex.Message;
            }

            return string.Empty;
        }

        static void ReinitializeHardwareMonitor()
        {
            lock (lockObject)
            {
                CloseComputerSafely("reinitialize");

                // Wait briefly after releasing handles. Avoid stopping PawnIO because other tools may share it.
                Thread.Sleep(250);

                InitializeHardwareMonitor();
            }
        }

        /// <summary>
        /// Best-effort PawnIO service check. It starts the service only when it is stopped.
        /// It intentionally does not stop/restart PawnIO because other hardware tools may share it.
        /// </summary>
        static string RestartPawnIoDriver()
        {
            return EnsurePawnIoReady();
        }

        static void TrimWorkingSetIfIdle(bool force = false)
        {
            DateTime now = DateTime.UtcNow;
            if (!force && (now - lastMemoryTrimUtc).TotalSeconds < MemoryTrimIntervalSeconds)
            {
                return;
            }

            lastMemoryTrimUtc = now;

            try
            {
                GC.Collect(0, GCCollectionMode.Optimized, false);
                using (var currentProcess = Process.GetCurrentProcess())
                {
                    SetProcessWorkingSetSize(currentProcess.Handle, TrimWorkingSetSentinel, TrimWorkingSetSentinel);
                }
            }
            catch
            {
            }
        }

        static void StartPipeServer()
        {
            while (running)
            {
                try
                {
                    using (var pipeServer = new NamedPipeServerStream(PipeName, PipeDirection.InOut))
                    {
                        // 等待客户端连接
                        pipeServer.WaitForConnection();

                        using (var reader = new StreamReader(pipeServer))
                        using (var writer = new StreamWriter(pipeServer) { AutoFlush = true })
                        {
                            ServeCommandLoop(reader, writer);
                        }
                    }
                }
                catch (Exception ex)
                {
                    if (running)
                    {
                        Console.WriteLine($"管道错误: {ex.Message}");
                        Thread.Sleep(1000); // 等待一秒后重试
                    }
                }
            }
        }

        static void ServeCommandLoop(TextReader reader, TextWriter writer)
        {
            while (running)
            {
                try
                {
                    string commandJson = reader.ReadLine();
                    if (commandJson == null)
                    {
                        break;
                    }
                    if (string.IsNullOrWhiteSpace(commandJson))
                    {
                        continue;
                    }

                    var command = JsonConvert.DeserializeObject<Command>(commandJson) ?? new Command();
                    var response = ProcessCommand(command);

                    string responseJson = JsonConvert.SerializeObject(response);
                    writer.WriteLine(responseJson);
                    writer.Flush();
                    TrimWorkingSetIfIdle();

                    if (string.Equals(command.Type, "Exit", StringComparison.Ordinal))
                    {
                        running = false;
                        break;
                    }
                }
                catch (Exception ex)
                {
                    var errorResponse = new Response
                    {
                        Success = false,
                        Error = ex.Message
                    };
                    string errorJson = JsonConvert.SerializeObject(errorResponse);
                    writer.WriteLine(errorJson);
                    writer.Flush();
                    break;
                }
            }
        }

        static Response ProcessCommand(Command command)
        {
            try
            {
                switch (command.Type)
                {
                    case "GetTemperature":
                        var selection = ParseTemperatureSelection(command.Data);
                        var data = GetTemperatureData(selection);
                        return new Response
                        {
                            Success = data.Success,
                            Error = data.Success ? string.Empty : data.Error,
                            Data = data
                        };

                    case "Ping":
                        return new Response
                        {
                            Success = true,
                            Data = new TemperatureData { Success = true }
                        };

                    case "RestartPawnIO":
                        return HandleRestartPawnIO();

                    case "Exit":
                        return new Response
                        {
                            Success = true
                        };

                    default:
                        return new Response
                        {
                            Success = false,
                            Error = "未知命令类型"
                        };
                }
            }
            catch (Exception ex)
            {
                return new Response
                {
                    Success = false,
                    Error = ex.Message
                };
            }
        }

        static Response HandleRestartPawnIO()
        {
            lock (lockObject)
            {
                // 1. Close existing Computer to release PawnIO handle
                CloseComputerSafely("restart-pawnio");

                // 2. Ensure PawnIO is running if it is stopped, then wait after handle release.
                string pawnIoMessage = RestartPawnIoDriver();
                Thread.Sleep(250);

                // 3. Reinitialize hardware monitor with a fresh handle.
                try
                {
                    InitializeHardwareMonitor();
                    consecutiveFailures = 0;

                    // 4. Do a test read to confirm it works or that fallback can supply data.
                    var testData = GetTemperatureDataUnsafe(new TemperatureSelection());
                    if (!testData.Success && !string.IsNullOrWhiteSpace(pawnIoMessage))
                    {
                        testData.Error = string.IsNullOrWhiteSpace(testData.Error)
                            ? pawnIoMessage
                            : testData.Error + "；" + pawnIoMessage;
                    }
                    return new Response
                    {
                        Success = testData.Success,
                        Error = testData.Success ? string.Empty : testData.Error,
                        Data = testData
                    };
                }
                catch (Exception ex)
                {
                    return new Response
                    {
                        Success = false,
                        Error = string.Format("重新初始化失败: {0}", ex.Message)
                    };
                }
            }
        }

        /// <summary>
        /// GetTemperatureData without acquiring lockObject (caller must hold the lock).
        /// </summary>
        static TemperatureSelection ParseTemperatureSelection(string raw)
        {
            if (string.IsNullOrWhiteSpace(raw))
            {
                return new TemperatureSelection();
            }

            try
            {
                return NormalizeTemperatureSelection(
                    JsonConvert.DeserializeObject<TemperatureSelection>(raw) ?? new TemperatureSelection()
                );
            }
            catch
            {
                return new TemperatureSelection();
            }
        }

        static TemperatureSelection NormalizeTemperatureSelection(TemperatureSelection selection)
        {
            if (selection == null)
            {
                return new TemperatureSelection();
            }

            selection.TempSource = NormalizeTempSource(selection.TempSource);
            selection.GpuDevice = NormalizeDeviceSelection(selection.GpuDevice);
            selection.CpuSensor = NormalizeSensorSelection(selection.CpuSensor);
            selection.GpuSensor = NormalizeSensorSelection(selection.GpuSensor);
            return selection;
        }

        static string NormalizeTempSource(string source)
        {
            if (string.Equals(source, "cpu", StringComparison.OrdinalIgnoreCase))
            {
                return "cpu";
            }
            if (string.Equals(source, "gpu", StringComparison.OrdinalIgnoreCase))
            {
                return "gpu";
            }
            return "max";
        }

        static string NormalizeDeviceSelection(string deviceKey)
        {
            return string.IsNullOrWhiteSpace(deviceKey) ? "auto" : deviceKey;
        }

        static string NormalizeSensorSelection(string sensorKey)
        {
            return string.IsNullOrWhiteSpace(sensorKey) ? "auto" : sensorKey;
        }

        static TemperatureData GetTemperatureDataUnsafe(TemperatureSelection selection)
        {
            selection = NormalizeTemperatureSelection(selection);
            var result = new TemperatureData
            {
                UpdateTime = DateTimeOffset.UtcNow.ToUnixTimeSeconds(),
                ControlSource = selection.TempSource
            };

            string hardwareError = string.Empty;
            string cpuModel = string.Empty;
            string gpuModel = string.Empty;
            var cpuSensors = new System.Collections.Generic.List<TemperatureSensor>();
            var cpuPowerSensors = new System.Collections.Generic.List<PowerSensor>();
            var gpuCandidates = new System.Collections.Generic.List<GpuCandidate>();
            var otherSensors = new System.Collections.Generic.List<TemperatureSensor>();
            int gpuIndex = 0;

            try
            {
                if (computer != null)
                {
                    // 精简模式且手动指定了 GPU：只刷新那一块 GPU（CPU 与其它硬件照常刷新）。
                    // 混合显卡笔记本上，刷新未选中的独显会不断把它从 D3cold 唤醒。
                    // 自动选择要比较各 GPU 当前是否带有效温度传感器，GUI 的设备列表也要
                    // 显示每块 GPU 的读数，这两种情况仍刷新全部 GPU。
                    IHardware onlyGpu = selection.Compact ? FindSelectedGpuHardware(selection.GpuDevice) : null;
                    // 本轮刷新和取值共享电源状态，避免把跳过刷新的旧值当作新读数。
                    var powerState = GpuPowerStateGate.Capture(computer);
                    UpdateHardware(onlyGpu, new UpdateVisitor(powerState.ShouldSkip));

                    foreach (IHardware hardware in computer.Hardware)
                    {
                        string otherPrefix = OtherSensorPrefix(hardware.HardwareType);
                        if (otherPrefix != null)
                        {
                            // 内存、硬盘、主板、EC、电源、电池……凡是 LibreHardwareMonitor
                            // 能报出温度的都收进来。CollectTemperatureSensors 会递归子硬件，
                            // 因此主板下面的 Super I/O、硬盘下面的各温区都不会漏。
                            CollectTemperatureSensors(hardware, otherPrefix, hardware.Name ?? string.Empty, hardware.Name ?? string.Empty, otherSensors);
                            continue;
                        }
                        if (hardware.HardwareType == HardwareType.Cpu)
                        {
                            if (cpuSensors.Count == 0)
                            {
                                cpuModel = hardware.Name ?? string.Empty;
                                CollectTemperatureSensors(hardware, "cpu", hardware.Name ?? string.Empty, string.Empty, cpuSensors);
                                CollectPowerSensors(hardware, "cpu", hardware.Name ?? string.Empty, string.Empty, cpuPowerSensors);
                            }
                        }
                        else if (hardware.HardwareType == HardwareType.GpuNvidia ||
                                 hardware.HardwareType == HardwareType.GpuAmd ||
                                 hardware.HardwareType == HardwareType.GpuIntel)
                        {
                            var sensors = new System.Collections.Generic.List<TemperatureSensor>();
                            var powerSensors = new System.Collections.Generic.List<PowerSensor>();
                            if (!powerState.ShouldSkip(hardware))
                            {
                                CollectTemperatureSensors(hardware, "gpu", hardware.Name ?? string.Empty, string.Empty, sensors);
                                CollectPowerSensors(hardware, "gpu", hardware.Name ?? string.Empty, string.Empty, powerSensors, MaxPlausibleGpuPowerWatts(hardware.Name));
                            }
                            gpuCandidates.Add(new GpuCandidate
                            {
                                Key = BuildGpuDeviceKey(hardware, gpuIndex),
                                Model = hardware.Name ?? string.Empty,
                                Vendor = GetGpuVendor(hardware.HardwareType),
                                HardwareType = hardware.HardwareType,
                                Sensors = sensors,
                                PowerSensors = powerSensors,
                            });
                            gpuIndex++;
                        }
                    }
                }
                else
                {
                    hardwareError = lastHardwareMonitorError;
                }
            }
            catch (Exception ex)
            {
                hardwareError = ex.Message;
                lastHardwareMonitorError = ex.Message;
            }

            // 这里刻意没有"兜底"读取 CPU 温度。Windows 温区（ACPI _TZ，无论经性能计数器
            // 还是 WMI MSAcpi_ThermalZoneTemperature 读取）报的是主板/外壳温区，不是 CPU
            // 核心温度：多数笔记本上它要么恒定不变、要么比真实核心温度低十几度。拿它去驱动
            // 风扇曲线只会得到错误的转速，还会把"PawnIO 没装好"这个真正的问题伪装成正常读数，
            // 让用户永远看不到可以一键修复的提示。读不到就如实报错。

            var selectedGpu = SelectGpuCandidate(gpuCandidates, selection.GpuDevice, selection.GpuSensor);
            var gpuSensors = selectedGpu != null ? selectedGpu.Sensors : new System.Collections.Generic.List<TemperatureSensor>();
            var gpuPowerSensors = selectedGpu != null ? selectedGpu.PowerSensors : new System.Collections.Generic.List<PowerSensor>();
            gpuModel = selectedGpu != null ? selectedGpu.Model : string.Empty;

            // "Windows" 曾用于匹配已移除的 "Windows Thermal Zone" 兜底传感器，不再需要。
            int cpuTemp = SelectTemperature(cpuSensors, selection.CpuSensor, new[] { "Average", "Package", "Tctl", "Tdie", "Core" });
            int gpuTemp = SelectTemperature(gpuSensors, selection.GpuSensor, new[] { "Average", "GPU Core", "Core", "Edge", "Junction", "Hot Spot", "Temperature" });
            double cpuPower = SelectPower(cpuPowerSensors, new[] { "CPU Package", "Package", "Package Power", "CPU PPT", "PPT" }, allowFallbackToFirst: false);
            double gpuPower = SelectPower(gpuPowerSensors, new[] { "GPU Power", "Board Power", "Total Graphics Power", "Power" }, allowFallbackToFirst: true);

            result.CpuTemp = cpuTemp;
            result.GpuTemp = gpuTemp;
            result.CpuPower = cpuPower;
            result.GpuPower = gpuPower;
            result.MaxTemp = Math.Max(cpuTemp, gpuTemp);
            result.ControlTemp = ResolveControlTemp(cpuTemp, gpuTemp, selection.TempSource);
            result.SelectedGpuDevice = selectedGpu != null ? selectedGpu.Key : selection.GpuDevice;
            result.CpuModel = cpuModel;
            result.GpuModel = gpuModel;
            result.OtherSensors = otherSensors.ToArray();
            if (selection.Compact)
            {
                // 标量读数与完整模式走同一条路径算出，完全一致；清单只回传多传感器平均
                // 要用的 CPU 传感器，其余由上层用最近一次完整结果回填。
                result.Compact = true;
                result.CpuSensors = FilterSelectedSensors(cpuSensors, selection.CpuSensors);
                result.GpuSensors = null;
                result.CpuPowerSensors = null;
                result.GpuPowerSensors = null;
                result.GpuDevices = null;
            }
            else
            {
                result.CpuSensors = cpuSensors.ToArray();
                result.GpuSensors = gpuSensors.ToArray();
                result.CpuPowerSensors = cpuPowerSensors.ToArray();
                result.GpuPowerSensors = gpuPowerSensors.ToArray();
                result.GpuDevices = gpuCandidates.Select(candidate => new TemperatureGpuDevice
                {
                    Key = candidate.Key,
                    Name = candidate.Model,
                    Vendor = candidate.Vendor,
                    Sensors = candidate.Sensors != null ? candidate.Sensors.ToArray() : Array.Empty<TemperatureSensor>(),
                    PowerSensors = candidate.PowerSensors != null ? candidate.PowerSensors.ToArray() : Array.Empty<PowerSensor>()
                }).ToArray();
            }

            // CPU 读不到就单独上报，哪怕 GPU 正常、整体 Success 仍为 true。
            // 没有这一条，"GPU 可读 + CPU 为空"会被当成完全正常的一次采样，
            // 用户只看到 CPU 显示"无数据"，却得不到任何原因和修复入口。
            result.CpuTempError = cpuTemp == 0 ? BuildCpuTemperatureError(hardwareError) : string.Empty;

            if (cpuTemp == 0 && gpuTemp == 0)
            {
                result.Success = false;
                result.Error = BuildTemperatureReadError(hardwareError);
            }
            else
            {
                result.Success = true;
                result.Error = string.Empty;
            }

            return result;
        }

        static bool IsGpuHardware(HardwareType hardwareType)
        {
            return hardwareType == HardwareType.GpuNvidia ||
                   hardwareType == HardwareType.GpuAmd ||
                   hardwareType == HardwareType.GpuIntel;
        }

        // FindSelectedGpuHardware 在刷新传感器之前按设备 key 找出手动指定的 GPU。
        // key 只由硬件类型、GPU 枚举序号与名称构成（与 GetTemperatureDataUnsafe 的编号
        // 方式相同），不依赖传感器读数。"auto" 或找不到时返回 null，表示刷新全部 GPU。
        static IHardware FindSelectedGpuHardware(string selectedDeviceKey)
        {
            if (computer == null || string.IsNullOrWhiteSpace(selectedDeviceKey) ||
                string.Equals(selectedDeviceKey, "auto", StringComparison.OrdinalIgnoreCase))
            {
                return null;
            }

            int gpuIndex = 0;
            foreach (IHardware hardware in computer.Hardware)
            {
                if (!IsGpuHardware(hardware.HardwareType))
                {
                    continue;
                }
                if (string.Equals(BuildGpuDeviceKey(hardware, gpuIndex), selectedDeviceKey, StringComparison.OrdinalIgnoreCase))
                {
                    return hardware;
                }
                gpuIndex++;
            }
            return null;
        }

        // UpdateHardware 刷新传感器读数。onlyGpu 为 null 时与 computer.Accept(updateVisitor)
        // 完全相同；否则跳过其余 GPU（它们的读数在本次结果里不会被用到）。
        static void UpdateHardware(IHardware onlyGpu, UpdateVisitor updateVisitor)
        {
            if (onlyGpu == null)
            {
                computer.Accept(updateVisitor);
                return;
            }

            foreach (IHardware hardware in computer.Hardware)
            {
                if (IsGpuHardware(hardware.HardwareType) && !ReferenceEquals(hardware, onlyGpu))
                {
                    continue;
                }
                hardware.Accept(updateVisitor);
            }
        }

        // FilterSelectedSensors 保留 key 命中所选列表的传感器（保持原顺序）。上层按 key
        // 不区分大小写匹配求平均，这里宁可多留也不能漏掉，否则平均值会与完整结果不同。
        static TemperatureSensor[] FilterSelectedSensors(System.Collections.Generic.List<TemperatureSensor> sensors, string[] selectedKeys)
        {
            if (sensors == null || sensors.Count == 0 || selectedKeys == null || selectedKeys.Length == 0)
            {
                return Array.Empty<TemperatureSensor>();
            }

            var selected = new System.Collections.Generic.List<TemperatureSensor>();
            foreach (var sensor in sensors)
            {
                if (sensor == null)
                {
                    continue;
                }
                foreach (string key in selectedKeys)
                {
                    if (key == null)
                    {
                        continue;
                    }
                    if (string.Equals(sensor.Key, key, StringComparison.OrdinalIgnoreCase) ||
                        string.Equals((sensor.Key ?? string.Empty).ToLowerInvariant(), key.ToLowerInvariant(), StringComparison.Ordinal))
                    {
                        selected.Add(sensor);
                        break;
                    }
                }
            }
            return selected.ToArray();
        }

        static string BuildCpuTemperatureError(string hardwareError)
        {
            string detail = !string.IsNullOrWhiteSpace(hardwareError) ? hardwareError : lastHardwareMonitorError;
            if (!string.IsNullOrWhiteSpace(detail))
            {
                return "未读取到 CPU 温度（硬件监控信息: " + detail + "）；" + PawnIoRemediationHint;
            }
            return "未读取到 CPU 温度；" + PawnIoRemediationHint;
        }

        static string BuildTemperatureReadError(string hardwareError)
        {
            var parts = new System.Collections.Generic.List<string>();
            parts.Add("未读取到有效的 CPU/GPU 温度");

            string detail = !string.IsNullOrWhiteSpace(hardwareError) ? hardwareError : lastHardwareMonitorError;
            if (!string.IsNullOrWhiteSpace(detail))
            {
                parts.Add("硬件监控信息: " + detail);
            }

            parts.Add(PawnIoRemediationHint);
            return string.Join("；", parts.ToArray());
        }

        static TemperatureData GetTemperatureData(TemperatureSelection selection)
        {
            lock (lockObject)
            {
                // GPU 监测开关变化时重建硬件监控实例：只有在 Computer 层面关闭
                // IsGpuEnabled 才能真正停止 NVAPI/NVML 轮询，避免独显被持续唤醒。
                bool wantGpu = !gpuMonitoringForcedOff && (selection == null || !selection.DisableGpu);
                bool wantExtended = selection != null && selection.ExtendedSensors;
                if (wantGpu != gpuMonitoringEnabled || wantExtended != extendedSensorsEnabled)
                {
                    LogInitProgress(string.Format("监测范围切换（GPU={0} 扩展传感器={1}），重建硬件监控实例",
                        wantGpu ? "启用" : "停用", wantExtended ? "启用" : "停用"));
                    gpuMonitoringEnabled = wantGpu;
                    extendedSensorsEnabled = wantExtended;
                    CloseComputerSafely("monitoring-scope-toggle");
                    InitializeHardwareMonitor();
                }

                var result = GetTemperatureDataUnsafe(selection);

                if (!result.Success || (result.CpuTemp == 0 && result.GpuTemp == 0))
                {
                    consecutiveFailures++;

                    // Auto-reinitialize after consecutive failures. This refreshes LHM/PawnIO handles
                    // without stopping the shared PawnIO driver service.
                    if (consecutiveFailures >= ConsecutiveFailuresBeforeReinit)
                    {
                        consecutiveFailures = 0;
                        result.Error = "连续读取失败，正在重新初始化温度监控并重新获取硬件句柄...";

                        ThreadPool.QueueUserWorkItem(_ =>
                        {
                            try { ReinitializeHardwareMonitor(); }
                            catch { }
                        });
                    }
                    else if (string.IsNullOrEmpty(result.Error))
                    {
                        result.Error = string.Format(
                            "未读取到有效的 CPU/GPU 温度（连续失败 {0}/{1}，达到阈值后将自动重新初始化温度监控）",
                            consecutiveFailures, ConsecutiveFailuresBeforeReinit);
                    }
                }
                else
                {
                    consecutiveFailures = 0;
                }

                return result;
            }
        }

        // OtherSensorPrefix 给 CPU/GPU 之外的硬件类别一个稳定的 Key 前缀。
        // 返回 null 表示"这类硬件由专门的分支处理，或者不该收集"。
        // 前缀同时充当上层的分组标识，沿用 cpu/ gpu/ 那一套约定。
        static string OtherSensorPrefix(HardwareType hardwareType)
        {
            switch (hardwareType)
            {
                case HardwareType.Memory:
                    return "memory";
                case HardwareType.Storage:
                    return "storage";
                case HardwareType.Motherboard:
                case HardwareType.SuperIO:
                    return "board";
                case HardwareType.EmbeddedController:
                    return "ec";
                case HardwareType.Cooler:
                    return "cooler";
                case HardwareType.Psu:
                    return "psu";
                case HardwareType.Battery:
                    return "battery";
                default:
                    // CPU 与各家 GPU 有各自的分支（要挑主温度、功耗、设备列表），
                    // Network/PowerMonitor 没有温度可读。
                    return null;
            }
        }

        static void CollectTemperatureSensors(IHardware hardware, string devicePrefix, string keyPath, string displayPath, System.Collections.Generic.List<TemperatureSensor> sensors)
        {
            foreach (ISensor sensor in hardware.Sensors)
            {
                if (sensor.SensorType != SensorType.Temperature || !sensor.Value.HasValue)
                {
                    continue;
                }

                int temp = (int)Math.Round(sensor.Value.Value);
                if (temp <= 0 || temp >= 150)
                {
                    continue;
                }

                string sensorPath = string.IsNullOrEmpty(keyPath) ? sensor.Name : keyPath + "/" + sensor.Name;
                sensors.Add(new TemperatureSensor
                {
                    Key = devicePrefix + "/" + sensorPath,
                    Name = string.IsNullOrEmpty(displayPath) ? sensor.Name : displayPath + " / " + sensor.Name,
                    Value = temp,
                });
            }

            foreach (IHardware subHardware in hardware.SubHardware)
            {
                string subKeyPath = string.IsNullOrEmpty(keyPath)
                    ? (subHardware.Name ?? string.Empty)
                    : keyPath + "/" + (subHardware.Name ?? string.Empty);
                string subDisplayPath = string.IsNullOrEmpty(displayPath)
                    ? (subHardware.Name ?? string.Empty)
                    : displayPath + " / " + (subHardware.Name ?? string.Empty);
                CollectTemperatureSensors(subHardware, devicePrefix, subKeyPath, subDisplayPath, sensors);
            }
        }

        // 读数上限只用来剔除物理上不可能的值，不是功耗墙。
        const double MaxPlausiblePowerWatts = 2000;
        // 笔记本独显的整卡功耗（含 Dynamic Boost）目前不超过 200 W，留出余量。
        // 桌面卡（5090 可到 600 W）不能套用这个上限。
        const double MaxPlausibleLaptopGpuPowerWatts = 250;

        // MaxPlausibleGpuPowerWatts 返回该 GPU 读数的可信上限。
        //
        // 混合输出的笔记本上，独显刚从 D3cold 唤醒时 NVML 的 nvmlDeviceGetPowerUsage
        // 会返回垃圾值，例如 RTX 4080 Laptop 报出 593 W（issue #41）。NVIDIA 移动版
        // 的型号名一律带 "Laptop"，凭它就能认出这类读数；剔除后界面显示 "--"，
        // 而不是一个离谱的数字，也不会污染历史曲线与散热收益统计。
        static double MaxPlausibleGpuPowerWatts(string gpuName)
        {
            if (!string.IsNullOrEmpty(gpuName) &&
                gpuName.IndexOf("Laptop", StringComparison.OrdinalIgnoreCase) >= 0)
            {
                return MaxPlausibleLaptopGpuPowerWatts;
            }
            return MaxPlausiblePowerWatts;
        }

        static void CollectPowerSensors(IHardware hardware, string devicePrefix, string keyPath, string displayPath, System.Collections.Generic.List<PowerSensor> sensors, double maxWatts = MaxPlausiblePowerWatts)
        {
            foreach (ISensor sensor in hardware.Sensors)
            {
                if (sensor.SensorType != SensorType.Power || !sensor.Value.HasValue)
                {
                    continue;
                }

                double watts = Math.Round(sensor.Value.Value, 1);
                if (watts <= 0 || watts > maxWatts)
                {
                    continue;
                }

                string sensorPath = string.IsNullOrEmpty(keyPath) ? sensor.Name : keyPath + "/" + sensor.Name;
                sensors.Add(new PowerSensor
                {
                    Key = devicePrefix + "/power/" + sensorPath,
                    Name = string.IsNullOrEmpty(displayPath) ? sensor.Name : displayPath + " / " + sensor.Name,
                    Value = watts,
                });
            }

            foreach (IHardware subHardware in hardware.SubHardware)
            {
                string subKeyPath = string.IsNullOrEmpty(keyPath)
                    ? (subHardware.Name ?? string.Empty)
                    : keyPath + "/" + (subHardware.Name ?? string.Empty);
                string subDisplayPath = string.IsNullOrEmpty(displayPath)
                    ? (subHardware.Name ?? string.Empty)
                    : displayPath + " / " + (subHardware.Name ?? string.Empty);
                CollectPowerSensors(subHardware, devicePrefix, subKeyPath, subDisplayPath, sensors, maxWatts);
            }
        }

        static int SelectTemperature(System.Collections.Generic.IReadOnlyList<TemperatureSensor> sensors, string selectedKey, string[] preferredSensorNames)
        {
            if (sensors == null || sensors.Count == 0)
            {
                return 0;
            }

            if (!string.Equals(selectedKey, "auto", StringComparison.OrdinalIgnoreCase))
            {
                foreach (var sensor in sensors)
                {
                    if (string.Equals(sensor.Key, selectedKey, StringComparison.OrdinalIgnoreCase))
                    {
                        return sensor.Value;
                    }
                }
            }

            foreach (var sensor in sensors)
            {
                if (ContainsAnyKeyword(sensor.Name, preferredSensorNames))
                {
                    return sensor.Value;
                }
            }

            return sensors[0].Value;
        }

        static double SelectPower(System.Collections.Generic.IReadOnlyList<PowerSensor> sensors, string[] preferredSensorNames, bool allowFallbackToFirst)
        {
            if (sensors == null || sensors.Count == 0)
            {
                return 0;
            }

            // 按关键字优先级逐个匹配（而不是“命中任一关键字的第一个传感器”），
            // 保证权威的包级传感器优先于泛化名称；同时跳过 "*Limit"（那是功耗上限
            // 常量，例如 PPT Limit，并非实时读数）。
            if (preferredSensorNames != null)
            {
                foreach (string keyword in preferredSensorNames)
                {
                    if (string.IsNullOrEmpty(keyword))
                    {
                        continue;
                    }

                    foreach (var sensor in sensors)
                    {
                        if (sensor == null || string.IsNullOrEmpty(sensor.Name))
                        {
                            continue;
                        }

                        if (sensor.Name.IndexOf("Limit", StringComparison.OrdinalIgnoreCase) >= 0)
                        {
                            continue;
                        }

                        if (sensor.Name.IndexOf(keyword, StringComparison.OrdinalIgnoreCase) >= 0)
                        {
                            return sensor.Value;
                        }
                    }
                }
            }

            return allowFallbackToFirst ? sensors[0].Value : 0;
        }

        static GpuCandidate SelectGpuCandidate(System.Collections.Generic.IReadOnlyList<GpuCandidate> candidates, string selectedDeviceKey, string selectedSensorKey)
        {
            if (candidates == null || candidates.Count == 0)
            {
                return null;
            }

            if (!string.Equals(selectedDeviceKey, "auto", StringComparison.OrdinalIgnoreCase))
            {
                foreach (var candidate in candidates)
                {
                    if (candidate != null && string.Equals(candidate.Key, selectedDeviceKey, StringComparison.OrdinalIgnoreCase))
                    {
                        return candidate;
                    }
                }
            }

            if (!string.Equals(selectedSensorKey, "auto", StringComparison.OrdinalIgnoreCase))
            {
                foreach (var candidate in candidates)
                {
                    if (candidate == null || candidate.Sensors == null)
                    {
                        continue;
                    }

                    foreach (var sensor in candidate.Sensors)
                    {
                        if (string.Equals(sensor.Key, selectedSensorKey, StringComparison.OrdinalIgnoreCase))
                        {
                            return candidate;
                        }
                    }
                }
            }

            GpuCandidate bestWithSensors = null;
            GpuCandidate bestFallback = null;

            foreach (var candidate in candidates)
            {
                if (candidate == null)
                {
                    continue;
                }

                if (bestFallback == null || CompareGpuCandidate(candidate, bestFallback) > 0)
                {
                    bestFallback = candidate;
                }

                if (candidate.Sensors != null && candidate.Sensors.Count > 0)
                {
                    if (bestWithSensors == null || CompareGpuCandidate(candidate, bestWithSensors) > 0)
                    {
                        bestWithSensors = candidate;
                    }
                }
            }

            return bestWithSensors ?? bestFallback;
        }

        static string BuildGpuDeviceKey(IHardware hardware, int index)
        {
            string vendor = GetGpuVendor(hardware.HardwareType);
            string name = hardware != null && !string.IsNullOrWhiteSpace(hardware.Name) ? hardware.Name.Trim() : "gpu";
            return string.Format("{0}:{1}:{2}", vendor, index, name);
        }

        static string GetGpuVendor(HardwareType hardwareType)
        {
            switch (hardwareType)
            {
                case HardwareType.GpuNvidia:
                    return "nvidia";
                case HardwareType.GpuAmd:
                    return "amd";
                case HardwareType.GpuIntel:
                    return "intel";
                default:
                    return "gpu";
            }
        }

        static int CompareGpuCandidate(GpuCandidate left, GpuCandidate right)
        {
            int leftPriority = GetGpuPriority(left);
            int rightPriority = GetGpuPriority(right);
            if (leftPriority != rightPriority)
            {
                return leftPriority - rightPriority;
            }

            int leftSensorCount = left != null && left.Sensors != null ? left.Sensors.Count : 0;
            int rightSensorCount = right != null && right.Sensors != null ? right.Sensors.Count : 0;
            return leftSensorCount - rightSensorCount;
        }

        static int GetGpuPriority(GpuCandidate candidate)
        {
            if (candidate == null)
            {
                return 0;
            }

            switch (candidate.HardwareType)
            {
                case HardwareType.GpuNvidia:
                    return 300;
                case HardwareType.GpuAmd:
                    return 200;
                case HardwareType.GpuIntel:
                    return 100;
                default:
                    return 0;
            }
        }

        static int ResolveControlTemp(int cpuTemp, int gpuTemp, string source)
        {
            switch (NormalizeTempSource(source))
            {
                case "cpu":
                    return cpuTemp;
                case "gpu":
                    return gpuTemp;
                default:
                    return Math.Max(cpuTemp, gpuTemp);
            }
        }

        static bool ContainsAnyKeyword(string source, string[] keywords)
        {
            if (string.IsNullOrEmpty(source) || keywords == null)
            {
                return false;
            }

            foreach (string keyword in keywords)
            {
                if (!string.IsNullOrEmpty(keyword) &&
                    source.IndexOf(keyword, StringComparison.OrdinalIgnoreCase) >= 0)
                {
                    return true;
                }
            }

            return false;
        }

        sealed class MutexHandle : IDisposable
        {
            private Mutex mutex;

            public MutexHandle(Mutex mutex)
            {
                this.mutex = mutex;
            }

            public void Dispose()
            {
                if (mutex == null)
                {
                    return;
                }

                try
                {
                    mutex.ReleaseMutex();
                }
                catch (ApplicationException)
                {
                }
            }
        }
    }
}
