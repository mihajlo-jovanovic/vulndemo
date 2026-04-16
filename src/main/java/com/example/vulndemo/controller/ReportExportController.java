package com.example.vulndemo.controller;

import com.example.vulndemo.auth.UserContext;
import com.example.vulndemo.service.ReportService;
import jakarta.servlet.http.HttpServletRequest;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
@RequestMapping("/api/reports")
public class ReportExportController {

    private final ReportService reportService;

    public ReportExportController(ReportService reportService) {
        this.reportService = reportService;
    }

    @GetMapping("/{reportId}/export")
    public String exportReport(@PathVariable Long reportId, HttpServletRequest request) {
        var ctx = (UserContext) request.getAttribute("userContext");
        if (ctx == null || !"support".equals(ctx.getRole())) {
            return "Access denied";
        }
        // FLAW: role check passed, but NO tenant scoping!
        return reportService.exportReport(reportId, ctx);
    }
}
