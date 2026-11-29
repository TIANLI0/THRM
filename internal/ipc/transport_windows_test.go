//go:build windows

package ipc

import (
	"net"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestPipeSecurityDescriptor(t *testing.T) {
	sddl := pipeSecurityDescriptor()
	if _, err := windows.SecurityDescriptorFromString(sddl); err != nil {
		t.Fatalf("SDDL %q 无法解析: %v", sddl, err)
	}
	// Everyone / 匿名 / 网络登录都不应出现在 ACL 里。
	for _, sid := range []string{";WD)", ";AN)", ";NU)", ";AU)", ";BU)"} {
		if strings.Contains(sddl, sid) {
			t.Errorf("SDDL %q 不应包含 %s", sddl, sid)
		}
	}
	if !strings.HasPrefix(sddl, "D:P(A;;GA;;;SY)(A;;GA;;;BA)") {
		t.Errorf("SDDL %q 应以 SYSTEM 与 Administrators 开头", sddl)
	}
	if windows.GetCurrentProcessToken().IsElevated() {
		if sddl != "D:P(A;;GA;;;SY)(A;;GA;;;BA)" {
			t.Errorf("已提权时只应允许 SYSTEM 与 Administrators，得到 %q", sddl)
		}
		return
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sddl, user.User.Sid.String()) {
		t.Errorf("未提权时应包含当前用户 SID，得到 %q", sddl)
	}
}

// 旧实例的句柄还没关时，同名管道的首个实例会被拒绝（ERROR_ACCESS_DENIED）。
// listenIPC 应等到旧句柄释放后成功，而不是立刻失败（CI 上 IPC 测试偶发失败的原因）。
func TestListenIPCWaitsForPreviousInstance(t *testing.T) {
	first, addr, err := listenIPC()
	if err != nil {
		t.Fatalf("listenIPC: %v", err)
	}
	accepted := make(chan net.Conn, 1)
	go func() {
		c, _ := first.Accept()
		accepted <- c
	}()
	client, err := dialIPC(addr, time.Second)
	if err != nil {
		_ = first.Close()
		t.Fatalf("dialIPC: %v", err)
	}
	server := <-accepted
	// 监听器已关，但两端连接句柄仍让管道实例存活，稍后才释放（同 Server.Stop 之后的情形）。
	_ = first.Close()
	go func() {
		time.Sleep(300 * time.Millisecond)
		if server != nil {
			_ = server.Close()
		}
		_ = client.Close()
	}()

	second, _, err := listenIPC()
	if err != nil {
		t.Fatalf("旧实例释放后应能重新监听: %v", err)
	}
	_ = second.Close()
}
